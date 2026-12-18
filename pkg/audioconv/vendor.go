// Vendoreo de ffmpeg (v0.14.1). Los builds estáticos de BtbN (rama n8.1,
// LGPL: decodifican cualquier entrada y traen los codificadores libopus,
// libvorbis, libmp3lame y aac) pesan ~137 MB cada uno: GitHub rechaza ficheros
// de ≥100 MB, así que se versionan partidos en trozos ≤90 MB con la suma de
// control del binario completo, exactamente igual que los paquetes CEF:
//
//	third_party/audioconv/ffmpeg.partNN        (Linux x86_64, estático)
//	third_party/audioconv/ffmpeg.exe.partNN    (Windows x86_64, estático)
//	third_party/audioconv/SHA256SUMS           sha256 de ffmpeg y ffmpeg.exe
//	third_party/audioconv/ffmpeg-LICENSE.txt   texto LGPL-2.1 de FFmpeg
//
// assembleVendored reensambla los trozos en streaming al caché del usuario
// (~/.cache/mvforge/audioconv/<exe> en Linux; %LOCALAPPDATA%\mvforge\audioconv
// en Windows), verifica el SHA-256 y devuelve la ruta ejecutable. Es
// idempotente: si el caché ya tiene el binario con el hash esperado se reusa
// tal cual. Así `mvforge build -audio-format …` funciona sin ffmpeg instalado
// en el sistema, en ambas plataformas y sin red.
package audioconv

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// vendoredPartsDir busca el primer root (los mismos de findAt:
// MVFORGE_THIRD_PARTY, third_party, junto al binario…) que contenga los
// trozos <sub>/<exe>.part00… y devuelve ese directorio.
func vendoredPartsDir(sub, exe string) (string, error) {
	var roots []string
	if v := os.Getenv("MVFORGE_THIRD_PARTY"); v != "" {
		roots = append(roots, v)
	}
	roots = append(roots, "third_party")
	if exePath, err := os.Executable(); err == nil {
		d := filepath.Dir(exePath)
		roots = append(roots, filepath.Join(d, "third_party"),
			filepath.Join(d, "..", "third_party"),
			filepath.Join(d, "..", "..", "third_party"))
	}
	first := filepath.Join("third_party", sub)
	for _, r := range roots {
		dir := filepath.Join(r, sub)
		if _, err := os.Stat(filepath.Join(dir, exe+".part00")); err == nil {
			return dir, nil
		}
	}
	return "", fmt.Errorf("audioconv: %s/%s.part00 no vendorizado (busqué en %s…)", first, exe, roots[0])
}

// loadParts resuelve y valida los trozos .partNN consecutivos del binario.
func loadParts(dir, exe string) ([]string, error) {
	matches, _ := filepath.Glob(filepath.Join(dir, exe+".part*"))
	sort.Strings(matches)
	if len(matches) == 0 {
		return nil, fmt.Errorf("audioconv: %s sin trozos .partNN en %s", exe, dir)
	}
	parts := make([]string, 0, len(matches))
	for i, m := range matches {
		want := fmt.Sprintf("%s.part%02d", exe, i)
		if filepath.Base(m) != want {
			return nil, fmt.Errorf("audioconv: %s incompleto en %s: falta %s", exe, dir, want)
		}
		parts = append(parts, m)
	}
	return parts, nil
}

// expectedSum devuelve el sha256 esperado del binario completo desde el
// SHA256SUMS vendorizado ("" cuando no existe o no lo lista).
func expectedSum(dir, exe string) string {
	data, err := os.ReadFile(filepath.Join(dir, "SHA256SUMS"))
	if err != nil {
		return ""
	}
	for _, line := range strings.Split(string(data), "\n") {
		fields := strings.Fields(strings.TrimSpace(line))
		if len(fields) == 2 && strings.TrimPrefix(fields[1], "*") == exe {
			return strings.ToLower(fields[0])
		}
	}
	return ""
}

// cachePath es donde assembleVendored materializa el binario
// (~/.cache/mvforge/audioconv/<exe>).
func cachePath(exe string) (string, error) {
	base, err := os.UserCacheDir()
	if err != nil {
		base = filepath.Join(os.TempDir(), "mvforge-cache")
	}
	return filepath.Join(base, "mvforge", "audioconv", exe), nil
}

// fileSum calcula el sha256 de un fichero en streaming.
func fileSum(p string) (string, int64, error) {
	f, err := os.Open(p)
	if err != nil {
		return "", 0, err
	}
	defer f.Close()
	h := sha256.New()
	n, err := io.Copy(h, f)
	if err != nil {
		return "", 0, err
	}
	return hex.EncodeToString(h.Sum(nil)), n, nil
}

// assembleVendored devuelve una ruta ejecutable para exe: el fichero directo
// de third_party si existe, el binario ya ensamblado del caché si su hash
// coincide, o el reensamblado verificado en streaming de los .partNN.
func assembleVendored(sub, exe string) (string, error) {
	dir, err := vendoredPartsDir(sub, exe)
	if err != nil {
		return "", err
	}
	// fichero completo ya vendorizado (sin partir): uso directo
	direct := filepath.Join(dir, exe)
	if st, err := os.Stat(direct); err == nil && st.Mode().IsRegular() {
		return direct, nil
	}
	parts, err := loadParts(dir, exe)
	if err != nil {
		return "", err
	}
	expected := expectedSum(dir, exe)

	target, err := cachePath(exe)
	if err != nil {
		return "", err
	}
	// reuso: mismo contenido que los trozos (hash o, sin SHA256SUMS, tamaño)
	if sum, size, err := fileSum(target); err == nil {
		wantSize := int64(0)
		for _, p := range parts {
			if st, err := os.Stat(p); err == nil {
				wantSize += st.Size()
			}
		}
		if (expected != "" && sum == expected) || (expected == "" && size == wantSize) {
			return target, nil
		}
	}

	partial := target + ".partial"
	if err := os.MkdirAll(filepath.Dir(partial), 0o755); err != nil {
		return "", err
	}
	out, err := os.OpenFile(partial, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o755)
	if err != nil {
		return "", err
	}
	h := sha256.New()
	readers := make([]io.Reader, 0, len(parts))
	files := make([]*os.File, 0, len(parts))
	for _, p := range parts {
		f, err := os.Open(p)
		if err != nil {
			out.Close()
			os.Remove(partial)
			return "", err
		}
		files = append(files, f)
		readers = append(readers, f)
	}
	_, copyErr := io.Copy(out, io.TeeReader(io.MultiReader(readers...), h))
	for _, f := range files {
		f.Close()
	}
	closeErr := out.Close()
	if copyErr != nil || closeErr != nil {
		os.Remove(partial)
		return "", fmt.Errorf("audioconv: reensamblando %s: %v", exe, firstErr(copyErr, closeErr))
	}
	if expected != "" {
		if sum := hex.EncodeToString(h.Sum(nil)); sum != expected {
			os.Remove(partial)
			return "", fmt.Errorf("audioconv: sha256 de %s reensamblado no coincide (%s ≠ %s de SHA256SUMS); trozos corruptos o incompletos", exe, sum, expected)
		}
	}
	if err := os.Rename(partial, target); err != nil {
		os.Remove(partial)
		return "", err
	}
	return target, nil
}

func firstErr(errs ...error) error {
	for _, e := range errs {
		if e != nil {
			return e
		}
	}
	return nil
}
