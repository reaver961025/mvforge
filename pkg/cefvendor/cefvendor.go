// Package cefvendor materializa la distribución CEF vendorizada en
// third_party/cef para que `mvforge build -runtime cef` funcione sin
// compilar nada y sin configurar [runtime] cef_dir.
//
// Layout vendorizado (los tarballs oficiales de cef-builds superan el límite
// de 100 MB por archivo de GitHub, así que se versionan partidos en trozos
// ≤90 MB con sus checksums):
//
//	third_party/cef/packages/cef_binary_<ver>_<plat>_minimal.tar.bz2.partNN
//	third_party/cef/packages/SHA256SUMS
//
// Ensure() reensambla y extrae los trozos en streaming (Go puro:
// compress/bzip2 + archive/tar, sin herramientas externas) al directorio de
// caché del usuario, verificando el SHA-256 del tarball reensamblado. La
// distribución extraída conserva el layout oficial (Release/, Resources/,
// include/, libcef_dll/, cmake/…): sirve como bundle del release — mvforge
// copia Release+Resources junto al lanzador — y como CEF_SDK_DIR para quien
// compile el runtime cef (taurin).
package cefvendor

import (
	"archive/tar"
	"compress/bzip2"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// Version y ChromiumVersion de la distribución vendorizada (canal stable de
// cef-builds: la más moderna disponible; el build de Linux enlaza contra
// glibc ≤ 2.35, así que corre en Ubuntu 22.04 o más nuevo).
const (
	Version         = "158.0.7+g8900448+chromium-158.0.8127.108"
	ChromiumVersion = "158.0.8127.108"
)

// markerName marca el directorio de caché con la versión extraída.
const markerName = ".mvforge-cef-vendor"

// DirName returns the vendor subdirectory for the platform
// (third_party/cef/linux64 | windows64).
func DirName(platform string) string {
	if platform == "windows" {
		return "windows64"
	}
	return "linux64"
}

// PackageBase returns the vendorized tarball base name for the platform
// (without the .partNN suffix).
func PackageBase(platform string) string {
	return fmt.Sprintf("cef_binary_%s_%s_minimal.tar.bz2", Version, DirName(platform))
}

func searchRoots() []string {
	var roots []string
	if v := os.Getenv("MVFORGE_THIRD_PARTY"); v != "" {
		roots = append(roots, v)
	}
	roots = append(roots, "third_party")
	if exe, err := os.Executable(); err == nil {
		d := filepath.Dir(exe)
		roots = append(roots, filepath.Join(d, "third_party"),
			filepath.Join(d, "..", "third_party"),
			filepath.Join(d, "..", "..", "third_party"))
	}
	return roots
}

// packagesDirs lists the candidate packages/ directories, in search order.
func packagesDirs() []string {
	var out []string
	for _, r := range searchRoots() {
		out = append(out, filepath.Join(r, "cef", "packages"))
	}
	return out
}

// chunk is one discovered vendorized tarball (a full base name + its parts).
type chunk struct {
	Dir     string // packages/ directory
	Base    string // tarball base name (cef_binary_..._minimal.tar.bz2)
	Version string // CEF version parsed from the base name
	Parts   []string
}

func parseVersion(base, platform string) string {
	v := strings.TrimPrefix(base, "cef_binary_")
	return strings.TrimSuffix(v, "_"+DirName(platform)+"_minimal.tar.bz2")
}

// FindChunks locates the vendorized tarball for the platform. The glob is
// version-agnostic so upgrading CEF (scripts/make_cef_packages.sh) needs no
// code change; with several versions present the newest wins.
func FindChunks(platform string) (*chunk, error) {
	plat := DirName(platform)
	for _, dir := range packagesDirs() {
		matches, _ := filepath.Glob(filepath.Join(dir, "cef_binary_*_"+plat+"_minimal.tar.bz2.part00"))
		sort.Strings(matches)
		if len(matches) == 0 {
			continue
		}
		p0 := matches[len(matches)-1]
		base := strings.TrimSuffix(filepath.Base(p0), ".part00")
		c := &chunk{Dir: dir, Base: base, Version: parseVersion(base, platform)}
		if err := c.loadParts(); err != nil {
			return nil, err
		}
		// primer root válido gana (MVFORGE_THIRD_PARTY tiene prioridad,
		// igual que Find() y el resto de Find* del repo)
		return c, nil
	}
	return nil, fmt.Errorf("cefvendor: no hay paquetes CEF vendorizados para %s (busqué cef_binary_*_%s_minimal.tar.bz2.part* en %s)",
		platform, plat, strings.Join(packagesDirs(), ", "))
}

// loadParts resolves and validates the consecutive .partNN files.
func (c *chunk) loadParts() error {
	matches, _ := filepath.Glob(filepath.Join(c.Dir, c.Base+".part*"))
	sort.Strings(matches)
	if len(matches) == 0 {
		return fmt.Errorf("cefvendor: %s sin trozos .partNN en %s", c.Base, c.Dir)
	}
	for i, m := range matches {
		want := fmt.Sprintf("%s.part%02d", c.Base, i)
		if filepath.Base(m) != want {
			return fmt.Errorf("cefvendor: %s incompleto: falta %s (trozos %d)", c.Base, want, len(matches))
		}
		c.Parts = append(c.Parts, m)
	}
	return nil
}

// readExpectedSum returns the sha256 expected for the reassembled tarball
// from the vendorized SHA256SUMS ("" when the file is absent).
func (c *chunk) readExpectedSum() string {
	data, err := os.ReadFile(filepath.Join(c.Dir, "SHA256SUMS"))
	if err != nil {
		return ""
	}
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) == 2 && strings.TrimPrefix(fields[1], "*") == c.Base {
			return strings.ToLower(fields[0])
		}
	}
	return ""
}

// sum identifies the exact vendorized content: the sha256 of the
// reassembled tarball when SHA256SUMS knows it, else the version. The cache
// marker stores this so a regenerated tarball (same version, different
// content — e.g. the strip optimization pass) forces a re-extract.
func (c *chunk) sum() string {
	if s := c.readExpectedSum(); s != "" {
		return s[:min(16, len(s))]
	}
	return c.Version
}

// Find reports an already-extracted CEF distribution for the platform: first
// the vendor dirs (third_party/cef/<plat>), then the user cache dir.
func Find(platform string) (string, bool) {
	plat := DirName(platform)
	var candidates []string
	for _, r := range searchRoots() {
		candidates = append(candidates, filepath.Join(r, "cef", plat))
	}
	if cache, err := CacheDir(platform); err == nil {
		candidates = append(candidates, cache)
	}
	for _, c := range candidates {
		if err := ValidateDist(c, platform); err == nil {
			return c, true
		}
	}
	return "", false
}

// CacheDir is where Ensure extracts the vendorized distribution
// (~/.cache/mvforge/cef/linux64 | %LOCALAPPDATA%\mvforge\cef\windows64).
func CacheDir(platform string) (string, error) {
	base, err := os.UserCacheDir()
	if err != nil {
		base = filepath.Join(os.TempDir(), "mvforge-cache")
	}
	return filepath.Join(base, "mvforge", "cef", DirName(platform)), nil
}

// Ensure returns a usable CEF distribution dir for the platform: an already
// extracted one (Find) or, failing that, the vendorized chunks extracted to
// the cache dir. log (optional) receives progress messages.
func Ensure(platform string, log func(string)) (string, error) {
	emit := func(m string) {
		if log != nil {
			log(m)
		}
	}
	if d, ok := Find(platform); ok {
		// si el caché no corresponde a los paquetes vendorizados actuales
		// (versión O contenido: mismo nombre pero tarball regenerado —
		// p.ej. el paso de strip/unstrip de make_cef_packages.sh), reextraer.
		// Sin esto, un usuario con el caché del tarball sin optimizar
		// (1.4 GB extraídos) seguiría usándolo aunque el repo ya vendorice
		// el bundle optimizado.
		if c, err := FindChunks(platform); err == nil && markerVersion(d) != c.sum() {
			emit("cefvendor: actualizando CEF vendorizado en el caché (" + markerVersion(d) + " → " + c.sum() + ")")
		} else {
			return d, nil
		}
	}
	c, err := FindChunks(platform)
	if err != nil {
		return "", err
	}
	emit(fmt.Sprintf("cefvendor: reensamblando y extrayendo %s (%d trozos)…", c.Base, len(c.Parts)))
	target, err := CacheDir(platform)
	if err != nil {
		return "", err
	}
	if err := c.extract(target, platform); err != nil {
		return "", err
	}
	emit(fmt.Sprintf("cefvendor: distribución CEF %s lista en %s", c.Version, target))
	return target, nil
}

func markerVersion(dir string) string {
	b, err := os.ReadFile(filepath.Join(dir, markerName))
	if err != nil {
		return ""
	}
	// Formato del marker: "<versión>\n<sha16 del tarball>" (nuevo) o
	// "<versión>" a secas (cachés viejos): el contenido completo, porque
	// Ensure compara contra c.sum() y un marker viejo sin sha nunca
	// coincide → re-extracción, justo lo buscado.
	return strings.TrimSpace(string(b))
}

// extract reassembles the parts in streaming (never writes the full tarball
// to disk), verifies sha256 against SHA256SUMS and extracts into target.
func (c *chunk) extract(target, platform string) error {
	partial := target + ".partial"
	if err := os.RemoveAll(partial); err != nil {
		return err
	}
	if err := os.MkdirAll(partial, 0o755); err != nil {
		return err
	}
	fail := func(err error) error {
		os.RemoveAll(partial)
		return err
	}
	files := make([]*os.File, 0, len(c.Parts))
	defer func() {
		for _, f := range files {
			f.Close()
		}
	}()
	var readers []io.Reader
	for _, p := range c.Parts {
		f, err := os.Open(p)
		if err != nil {
			return fail(err)
		}
		files = append(files, f)
		readers = append(readers, f)
	}
	h := sha256.New()
	br := bzip2.NewReader(io.TeeReader(io.MultiReader(readers...), h))
	tr := tar.NewReader(br)
	n := 0
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return fail(fmt.Errorf("cefvendor: tar de %s: %w", c.Base, err))
		}
		rel, err := relInside(hdr.Name)
		if err != nil {
			return fail(err)
		}
		if rel == "" {
			continue // entrada del directorio raíz del tarball
		}
		dst := filepath.Join(partial, rel)
		switch hdr.Typeflag {
		case tar.TypeDir:
			if err := os.MkdirAll(dst, os.FileMode(hdr.Mode)&0o777|0o700); err != nil {
				return fail(err)
			}
		case tar.TypeReg:
			if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
				return fail(err)
			}
			if err := writeFile(dst, tr, os.FileMode(hdr.Mode)&0o777|0o600); err != nil {
				return fail(err)
			}
		case tar.TypeSymlink:
			if strings.HasPrefix(hdr.Linkname, "/") || filepath.IsAbs(hdr.Linkname) ||
				containsDotDot(hdr.Linkname) {
				continue // symlink raro en el tarball: no lo recreamos
			}
			if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
				return fail(err)
			}
			os.Remove(dst)
			if err := os.Symlink(hdr.Linkname, dst); err != nil && !os.IsExist(err) {
				return fail(err)
			}
		default:
			continue // char/block/fifo: no pertenecen a la distribución
		}
		n++
	}
	// drena el resto del stream comprimido: tar se detiene en los dos bloques
	// cero del final y sin esto el hash no cubriría la cola del tarball
	if _, err := io.Copy(io.Discard, br); err != nil {
		return fail(fmt.Errorf("cefvendor: cola de %s: %w", c.Base, err))
	}
	if n == 0 {
		return fail(fmt.Errorf("cefvendor: %s no contiene archivos", c.Base))
	}
	sum := hex.EncodeToString(h.Sum(nil))
	if expected := c.readExpectedSum(); expected != "" && sum != expected {
		return fail(fmt.Errorf("cefvendor: sha256 de %s reensamblado no coincide (%s ≠ %s de SHA256SUMS); trozos corruptos o incompletos", c.Base, sum, expected))
	}
	if err := ValidateDist(partial, platform); err != nil {
		return fail(err)
	}
	if err := os.RemoveAll(target); err != nil {
		return fail(err)
	}
	if err := os.Rename(partial, target); err != nil {
		return fail(err)
	}
	// el marker lleva la versión y el sha del tarball: contenido distinto
	// (p.ej. tarball re-optimizado) → re-extracción aunque la versión no
	// cambie. Formato: "<versión>\n<sha16>" (el viejo "<versión>" también
	// se acepta al leer y fuerza re-extraer porque no coincide).
	if err := os.WriteFile(filepath.Join(target, markerName), []byte(c.Version+"\n"+c.sum()+"\n"), 0o644); err != nil {
		return fail(err)
	}
	return nil
}

// relInside strips the tarball top directory and guarantees the path stays
// inside the extraction root (sin ".." ni rutas absolutas).
func relInside(name string) (string, error) {
	name = strings.TrimPrefix(name, "./")
	name = strings.TrimSuffix(name, "/")
	if name == "" {
		return "", nil
	}
	i := strings.Index(name, "/")
	if i < 0 {
		return "", nil // la carpeta raíz del tarball
	}
	rel := name[i+1:]
	if rel == "" {
		return "", nil
	}
	if containsDotDot(rel) || strings.HasPrefix(rel, "/") {
		return "", fmt.Errorf("cefvendor: entrada sospechosa en el tarball: %q", name)
	}
	return filepath.Clean(rel), nil
}

func containsDotDot(p string) bool {
	for _, part := range strings.Split(p, "/") {
		if part == ".." {
			return true
		}
	}
	return false
}

func writeFile(dst string, r io.Reader, perm os.FileMode) error {
	f, err := os.OpenFile(dst+".tmp", os.O_CREATE|os.O_WRONLY|os.O_TRUNC, perm)
	if err != nil {
		return err
	}
	if _, err = io.Copy(f, r); err != nil {
		f.Close()
		os.Remove(dst + ".tmp")
		return err
	}
	if err = f.Close(); err != nil {
		os.Remove(dst + ".tmp")
		return err
	}
	if err = os.Rename(dst+".tmp", dst); err != nil {
		return err
	}
	return nil
}

// Status describes the vendorized CEF state for doctor: an extracted dist, a
// packages/ dir pending extraction, or "" when nothing is vendorized.
func Status(platform string) string {
	if d, ok := Find(platform); ok {
		return fmt.Sprintf("distribución CEF vendorizada %s (Chromium %s): %s", PackageVersion(platform), ChromiumVersion, d)
	}
	if _, err := FindChunks(platform); err == nil {
		return fmt.Sprintf("paquetes CEF vendorizados (Chromium %s) en third_party/cef/packages — se extraen al construir con runtime=cef", ChromiumVersion)
	}
	return ""
}

// PackageVersion is the vendorized CEF version (or the compiled-in constant
// when no packages are found).
func PackageVersion(platform string) string {
	if c, err := FindChunks(platform); err == nil && c.Version != "" {
		return c.Version
	}
	return Version
}

// ValidateDist checks that dir looks like a complete official CEF
// distribution for the platform (Release/ + Resources/). The flat bundle
// layout (icudtl.dat, libcef.*, *.pak junto al ejecutable) se valida con
// taurinrt.ValidateCefBundle; aquí solo aceptamos el layout oficial para no
// confundir directorios cualesquiera con una distribución extraída.
func ValidateDist(dir, platform string) error {
	lib := "libcef.so"
	if platform == "windows" {
		lib = "libcef.dll"
	}
	if st, err := os.Stat(filepath.Join(dir, "Release", lib)); err != nil || st.IsDir() {
		return fmt.Errorf("cefvendor: %s no es una distribución CEF oficial (falta Release/%s)", dir, lib)
	}
	if platform == "windows" {
		if st, err := os.Stat(filepath.Join(dir, "Release", "chrome_elf.dll")); err != nil || st.IsDir() {
			return fmt.Errorf("cefvendor: %s no es una distribución CEF oficial (falta Release/chrome_elf.dll)", dir)
		}
	}
	if !anyFile(filepath.Join(dir, "Release"), "icudtl.dat") &&
		!anyFile(filepath.Join(dir, "Resources"), "icudtl.dat") {
		return fmt.Errorf("cefvendor: %s no es una distribución CEF oficial (falta icudtl.dat)", dir)
	}
	if len(paks(filepath.Join(dir, "Release"))) == 0 && len(paks(filepath.Join(dir, "Resources"))) == 0 {
		return fmt.Errorf("cefvendor: %s no es una distribución CEF oficial (faltan *.pak)", dir)
	}
	return nil
}

func anyFile(dir, name string) bool {
	st, err := os.Stat(filepath.Join(dir, name))
	return err == nil && !st.IsDir()
}

func paks(dir string) []string {
	m, _ := filepath.Glob(filepath.Join(dir, "*.pak"))
	return m
}
