// Package audioconv convierte el audio del juego al formato final elegido
// (v0.14). Historia: el paso original solo convertía WAV → OGG Opus a 96k,
// porque WAV (PCM sin comprimir) es el payload más gordo que puede quedar en
// un proyecto MV. v0.14 lo generaliza:
//
//   - formatos finales: opus (contenedor OGG), vorbis (OGG), mp3 y aac (M4A);
//   - bitrate configurable por build ([audio] bitrate / -audio-bitrate);
//   - PurgeDeadFormats: elimina los duplicados de audio en extensiones que el
//     motor nunca pide en el release destino (RPG Maker MV pide '.ogg' —o
//     '.m4a' cuando el webview no soporta OGG— y jamás '.mp3'/'.wav': esos
//     ficheros son peso muerto).
//
// El motor MV referencia el audio por NOMBRE sin extensión en data/*.json y
// añade la extensión en runtime (AudioManager.audioFileExt → canPlayOgg), así
// que la extensión de salida no depende del nombre del fichero de origen sino
// del runtime destino; por eso opus/vorbis viajan dentro de un ".ogg" (el
// decodeAudioData del webview decide por contenido, no por nombre) y mp3/aac
// necesitan el parche de audioFileExt de pkg/refrewrite.
//
// Codificadores: para transcodificar desde formatos comprimidos (OGG/M4A/MP3)
// se necesita ffmpeg (decodifica cualquier entrada); se descubre el ffmpeg
// vendoreado (third_party/audioconv) primero y el del PATH después. opusenc
// (opus-tools, vendoreado estático) solo lee WAV/FLAC/AIFF y solo produce
// Opus: sigue siendo el codificador del modo legado (WAV → OGG Opus) y del
// formato opus cuando las fuentes son WAV/FLAC. Sin codificador disponible el
// paso se omite con aviso — el pipeline nunca falla por su culpa.
package audioconv

import (
	"context"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"

	"github.com/reaver961025/mvforge/pkg/convcache"
)

// Encoder is one discovered audio encoder.
type Encoder struct {
	// Kind: "opusenc" or "ffmpeg".
	Kind string
	// Path is the resolved binary path.
	Path string
	// ver cachea perezosamente la versión real del binario (-version):
	// entra en la clave del caché de conversiones para que dos ffmpeg
	// distintos (7.x vs 8.x, sistema vs vendorizado) nunca compartan
	// resultados. verOnce garantiza que el binario se invoque una sola vez.
	ver     string
	verOnce sync.Once
}

// Format is the final audio format of a release.
type Format string

const (
	FormatOpus   Format = "opus"
	FormatVorbis Format = "vorbis"
	FormatMP3    Format = "mp3"
	FormatAAC    Format = "aac"
)

// ParseFormat validates a user-supplied format name (with aliases:
// "ogg"→vorbis, "m4a"→aac).
func ParseFormat(s string) (Format, bool) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "opus":
		return FormatOpus, true
	case "vorbis", "ogg":
		return FormatVorbis, true
	case "mp3":
		return FormatMP3, true
	case "aac", "m4a":
		return FormatAAC, true
	}
	return "", false
}

// Ext is the file extension the RPG Maker engine requests for the format:
// opus and vorbis travel inside an OGG container (".ogg"); mp3 → ".mp3";
// aac → ".m4a".
func (f Format) Ext() string {
	switch f {
	case FormatMP3:
		return ".mp3"
	case FormatAAC:
		return ".m4a"
	default:
		return ".ogg"
	}
}

// DefaultBitrate is the fallback kbit/s when the build pins none.
func (f Format) DefaultBitrate() int {
	switch f {
	case FormatOpus:
		return 64
	case FormatVorbis:
		return 80
	default: // mp3, aac
		return 96
	}
}

// AudioExts are the file extensions treated as game audio (transcode
// candidates and purge targets). Longest-first does not matter here: the set
// has no prefix collisions.
var AudioExts = []string{".wav", ".flac", ".aiff", ".aif", ".mp3", ".m4a", ".aac", ".ogg", ".opus", ".wma"}

// NormalizeExt lower-cases an extension and guarantees the leading dot
// ("ogg" → ".ogg"; ".OGG" → ".ogg"; "" → "").
func NormalizeExt(e string) string {
	e = strings.ToLower(strings.TrimSpace(e))
	if e == "" {
		return ""
	}
	if !strings.HasPrefix(e, ".") {
		e = "." + e
	}
	return e
}

// AutoKeepExts returns the audio extensions the engine can actually request
// on a release: OGG everywhere (WebKitGTK, WebView2 y CEF decodifican OGG;
// el motor MV devuelve '.ogg' cuando canPlayOgg). includeWeb añade ".m4a"
// porque un zip web puede abrirse en Safari/iOS, donde el motor pide '.m4a'.
func AutoKeepExts(includeWeb bool) []string {
	if includeWeb {
		return []string{".ogg", ".m4a"}
	}
	return []string{".ogg"}
}

// AutoKeepExtsFor es AutoKeepExts parametrizado por motor: engineExts son
// las extensiones que el motor del proyecto puede pedir (MV: .ogg y .m4a
// en builds web; MZ: solo .ogg — Safari se apaña con el decodificador
// WASM vorbis). includeWeb añade las extensiones marcadas para web del
// propio Spec.
func AutoKeepExtsFor(includeWeb bool, engineExts []string) []string {
	if len(engineExts) == 0 {
		return AutoKeepExts(includeWeb)
	}
	if !includeWeb {
		// escritorio: solo la primera (la extensión por defecto del motor)
		return []string{engineExts[0]}
	}
	out := append([]string{}, engineExts...)
	sort.Strings(out)
	return out
}

// Result describes one file conversion (or skipped candidate).
type Result struct {
	Src       string `json:"src"`
	Dst       string `json:"dst"`
	OrigBytes int64  `json:"orig_bytes"`
	NewBytes  int64  `json:"new_bytes"`
	Skipped   bool   `json:"skipped"` // dry-run or dst already present
	CacheHit  bool   `json:"cache_hit"`
	Err       error  `json:"-"`
}

// Find discovers the legacy encoder: vendored third_party/audioconv binary
// first, then the system PATH. opusenc is preferred (single-purpose,
// static-friendly); ffmpeg needs libopus support, which the command verifies
// by usage.
func Find() (*Encoder, error) {
	return FindFor(runtime.GOOS)
}

// FindFFmpeg discovers an ffmpeg able to transcode from ANY audio input
// (vorbis/m4a/mp3 included): vendored third_party/audioconv/ffmpeg first,
// then the system PATH. This is the encoder of the multi-format stage.
func FindFFmpeg() (*Encoder, error) {
	return findKind("ffmpeg")
}

// FindFor is Find parameterized by the host OS so both binary name variants
// (opusenc / opusenc.exe) are testable from any platform.
func FindFor(goos string) (*Encoder, error) {
	name := "opusenc"
	if goos == "windows" {
		name = "opusenc.exe"
	}
	if e, err := findAt("audioconv", name); err == nil {
		return e, nil
	}
	if e, err := findAt("audioconv", "ffmpeg"); err == nil {
		return e, nil
	}
	if p, err := exec.LookPath("opusenc"); err == nil {
		return &Encoder{Kind: "opusenc", Path: p}, nil
	}
	if p, err := exec.LookPath("ffmpeg"); err == nil {
		return &Encoder{Kind: "ffmpeg", Path: p}, nil
	}
	return nil, fmt.Errorf("audioconv: no hay codificador (third_party/audioconv/opusenc|ffmpeg, opusenc o ffmpeg en el PATH)")
}

func findKind(kind string) (*Encoder, error) {
	exe := kind
	if runtime.GOOS == "windows" {
		exe += ".exe"
	}
	if e, err := findAt("audioconv", exe); err == nil {
		return e, nil
	}
	if p, err := exec.LookPath(kind); err == nil {
		return &Encoder{Kind: kind, Path: p}, nil
	}
	return nil, fmt.Errorf("audioconv: ffmpeg no disponible (third_party/audioconv/ffmpeg o en el PATH): hace falta para transcodificar desde OGG/M4A/MP3")
}

// findAt resolves <root>/audioconv/<exe> across the vendored roots
// (MVFORGE_THIRD_PARTY, third_party, junto al binario…); el fichero completo
// o, si solo hay trozos .partNN (>100 MB partido para GitHub), el binario
// reensamblado en el caché del usuario.
func findAt(sub, exe string) (*Encoder, error) {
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
	for _, r := range roots {
		p := filepath.Join(r, sub, exe)
		if st, err := os.Stat(p); err == nil && st.Mode().IsRegular() {
			kind := strings.TrimSuffix(exe, filepath.Ext(exe))
			if strings.HasPrefix(kind, "ffmpeg") {
				kind = "ffmpeg"
			}
			// absoluta: los builds en paralelo y los comandos con
			// cmd.Dir propio no resolverían una ruta relativa
			if abs, err := filepath.Abs(p); err == nil {
				p = abs
			}
			return &Encoder{Kind: kind, Path: p}, nil
		}
	}
	// v0.14.1: binario vendorizado partido en .partNN (ffmpeg pesa ~137 MB,
	// por encima del límite de 100 MB de GitHub — igual que los paquetes
	// CEF): reensamblar en streaming al caché del usuario y usarlo.
	if p, err := assembleVendored(sub, exe); err == nil {
		kind := strings.TrimSuffix(exe, filepath.Ext(exe))
		if strings.HasPrefix(kind, "ffmpeg") {
			kind = "ffmpeg"
		}
		return &Encoder{Kind: kind, Path: p}, nil
	}
	return nil, fmt.Errorf("audioconv: third_party/%s/%s no vendoreado", sub, exe)
}

// Name is a human-readable identity line.
func (e *Encoder) Name() string {
	return e.Kind + " (" + e.Path + ")"
}

// cacheTag identifica el codificador en las claves del caché de conversiones:
// kind + versión real del binario (dos ffmpeg que producen bitstreams
// distintos no deben compartir resultados). Si la versión no se puede leer
// (-version/--version fallan), queda solo el kind.
func (e *Encoder) cacheTag() string {
	e.verOnce.Do(func() {
		flag := "-version"
		if e.Kind == "opusenc" {
			flag = "--version"
		}
		if out, err := exec.CommandContext(context.Background(), e.Path, flag).CombinedOutput(); err == nil {
			line, _, _ := strings.Cut(string(out), "\n")
			if f := strings.Fields(line); len(f) >= 3 {
				e.ver = f[2]
			}
		}
	})
	if e.ver == "" {
		return e.Kind
	}
	return e.Kind + "/" + e.ver
}

// decodable reports whether the encoder can read srcExt input. opusenc only
// reads uncompressed sources and only produces Opus; ffmpeg reads anything.
func (e *Encoder) decodable(srcExt string) bool {
	if e.Kind == "ffmpeg" {
		return true
	}
	switch srcExt {
	case ".wav", ".flac", ".aiff", ".aif":
		return true
	}
	return false
}

// Convert encodes src to dst (same base name) in the given format and
// bitrate. Bitrate 0 keeps the format's default. Opus is VBR (the bitrate is
// a target), Vorbis/MP3/AAC get -b:a; 20-40x smaller than PCM sources and
// roughly 2x smaller than Vorbis at comparable transparency.
func (e *Encoder) Convert(ctx context.Context, src, dst string, f Format, bitrate int) error {
	if bitrate <= 0 {
		bitrate = f.DefaultBitrate()
	}
	br := fmt.Sprintf("%dk", bitrate)
	var cmd *exec.Cmd
	switch e.Kind {
	case "opusenc":
		if f != FormatOpus {
			return fmt.Errorf("%s: opusenc solo produce Opus (formato %s pedirá %s): instala ffmpeg",
				filepath.Base(src), f, f.Ext())
		}
		cmd = exec.CommandContext(ctx, e.Path, "--bitrate", fmt.Sprint(bitrate), src, dst)
	default: // ffmpeg
		codec := ""
		switch f {
		case FormatOpus:
			codec = "libopus"
		case FormatVorbis:
			codec = "libvorbis"
		case FormatMP3:
			codec = "libmp3lame"
		case FormatAAC:
			codec = "aac"
		default:
			return fmt.Errorf("audioconv: formato desconocido %q", string(f))
		}
		cmd = exec.CommandContext(ctx, e.Path, "-y", "-loglevel", "error",
			"-i", src, "-c:a", codec, "-b:a", br, dst)
	}
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("%s: %w: %s", filepath.Base(src), err, tailN(string(out), 3))
	}
	return nil
}

// Opts configures a full-tree conversion pass.
type Opts struct {
	// Format "" keeps the legacy behavior: only .wav sources become .ogg
	// (Opus, bitrate 96 — exactly what pre-0.14 builds did), everything
	// else is left untouched. A real format transcodes EVERY audio file.
	Format Format
	// Bitrate in kbit/s; 0 = Format.DefaultBitrate() (legacy: 96).
	Bitrate int
}

// ConvertTree converts the audio tree under audioDir.
//
// Format "" (legacy): every .wav becomes .ogg (Opus 96k, same base name) and
// everything else is left untouched — exactly what pre-0.14 builds did.
//
// Format opus/vorbis/mp3/aac: EVERY base name ends with exactly ONE file in
// the format's extension. Names usually arrive duplicated (Theme1.ogg +
// Theme1.m4a + Theme1.mp3: RPG Maker requests a single extension per name at
// runtime), so one REPRESENTATIVE source per name is transcoded — preferring
// the highest-fidelity available (.wav/.flac first, then .ogg, then the
// compressed rest) — and its same-name siblings are removed once the
// conversion succeeded. A file already sitting at the target extension is
// re-encoded in place (Ogg Vorbis → Ogg Opus is the whole point), writing
// through a temp file + rename so a hardlinked staging copy never truncates
// the original project file.
//
// With dryRun the original files are left untouched and results are skipped
// candidates. cache (optional) persiste las conversiones entre builds: un
// hit copia el resultado anterior sin volver a codificar.
func (e *Encoder) ConvertTree(ctx context.Context, audioDir string, o Opts, parallelism int, dryRun bool, cache *convcache.Cache) ([]Result, error) {
	var encVer string
	if cache != nil {
		// el codificador entra en la clave: cambiar opusenc→ffmpeg, la
		// versión del binario o el formato cambia el bitstream
		encVer = e.cacheTag()
	}

	legacy := o.Format == ""
	format := o.Format
	if legacy {
		format = FormatOpus // WAV → OGG Opus como en v0.13
	}
	bitrate := o.Bitrate
	if legacy && bitrate <= 0 {
		bitrate = 96 // DefaultOpusBitrate histórico
	}
	targetExt := format.Ext()

	// fuentes: un representante por nombre base (modo formato) o solo .wav
	// (modo legado). siblings: duplicados del mismo nombre a borrar tras
	// convertir con éxito al representativo.
	var srcs []string
	siblings := map[string][]string{}
	if legacy {
		_ = filepath.WalkDir(audioDir, func(p string, d fs.DirEntry, err error) error {
			if err != nil || !d.Type().IsRegular() {
				return nil
			}
			if strings.EqualFold(filepath.Ext(d.Name()), ".wav") {
				srcs = append(srcs, p)
			}
			return nil
		})
	} else {
		// un representante por nombre base: el motor pide UNA extensión por
		// nombre en runtime, así que los duplicados se consolidan
		byBase := map[string][]string{}
		_ = filepath.WalkDir(audioDir, func(p string, d fs.DirEntry, err error) error {
			if err != nil || !d.Type().IsRegular() {
				return nil
			}
			ext := strings.ToLower(filepath.Ext(d.Name()))
			if !extIn(AudioExts, ext) {
				return nil
			}
			// clave por CARPETA+nombre: bgm/A.ogg y se/A.ogg son sonidos
			// distintos para el motor (resuelve audio por carpeta+nombre);
			// solo los duplicados dentro de la misma carpeta se consolidan
			key := filepath.Dir(p) + string(filepath.Separator) + strings.TrimSuffix(d.Name(), filepath.Ext(d.Name()))
			byBase[key] = append(byBase[key], p)
			return nil
		})
		var names []string
		for b := range byBase {
			names = append(names, b)
		}
		sort.Strings(names) // determinista
		for _, b := range names {
			rep := representativeFile(byBase[b], targetExt)
			srcs = append(srcs, rep)
			for _, p := range byBase[b] {
				if p != rep {
					siblings[rep] = append(siblings[rep], p)
				}
			}
		}
	}
	sort.Strings(srcs)

	if parallelism <= 0 {
		parallelism = runtime.NumCPU()
	}
	if parallelism > 16 {
		parallelism = 16
	}

	results := make([]Result, len(srcs))
	jobs := make(chan int)
	var wg sync.WaitGroup
	var firstErr error
	var errMu sync.Mutex
	for w := 0; w < parallelism; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range jobs {
				src := srcs[i]
				dst := strings.TrimSuffix(src, filepath.Ext(src)) + targetExt
				r := Result{Src: src, Dst: dst}
				if st, err := os.Stat(src); err == nil {
					r.OrigBytes = st.Size()
				}
				srcExt := strings.ToLower(filepath.Ext(src))
				if !e.decodable(srcExt) {
					r.Err = fmt.Errorf("%s: el codificador %s no lee %s (instala ffmpeg)",
						filepath.Base(src), e.Kind, srcExt)
					r.Dst = ""
					results[i] = r
					continue
				}
				if dryRun {
					r.Skipped = true
					results[i] = r
					continue
				}
				if err := ctx.Err(); err != nil {
					r.Err = err
					results[i] = r
					continue
				}
				// caché de conversiones: mismo origen+formato+bitrate ya
				// codificado en un build anterior → copia sin gastar CPU
				if cache != nil {
					if srcHash, err := convcache.HashFile(src); err == nil {
						k := convcache.Key{Kind: string(format), SrcHash: srcHash,
							Params: "br=" + fmt.Sprint(bitrate), Encoder: encVer}
						if hit, _ := cache.Get(k); hit != "" {
							if err := placeConverted(hit, src, dst); err == nil {
								removeSiblings(siblings[src])
								if st, err := os.Stat(dst); err == nil {
									r.NewBytes = st.Size()
								}
								r.CacheHit = true
								results[i] = r
								continue
							}
						}
					}
				}
				if err := e.convertInPlace(ctx, src, dst, format, bitrate); err != nil {
					r.Err = err
					r.Dst = ""
					results[i] = r
					errMu.Lock()
					if firstErr == nil {
						firstErr = err
					}
					errMu.Unlock()
					continue
				}
				// los duplicados del mismo nombre sobran: el representativo
				// transcodificado ya cubre el nombre
				removeSiblings(siblings[src])
				if st, err := os.Stat(dst); err == nil {
					r.NewBytes = st.Size()
				}
				// alimentar el caché con conversiones nuevas
				if cache != nil {
					if srcHash, err := convcache.HashFile(src); err == nil {
						k := convcache.Key{Kind: string(format), SrcHash: srcHash,
							Params: "br=" + fmt.Sprint(bitrate), Encoder: encVer}
						_ = cache.Put(k, dst, src) // fallo de caché no rompe el build
					}
				}
				results[i] = r
			}
		}()
	}
	for i := range srcs {
		jobs <- i
	}
	close(jobs)
	wg.Wait()
	return results, firstErr
}

// representativeFile elige el fichero que se transcodifica para un nombre:
// el que ya tiene la extensión destino (re-encode en sitio) o, si no, el de
// mayor fidelidad disponible (WAV/FLAC antes que OGG, antes que M4A/MP3…).
// El orden es determinista.
func representativeFile(paths []string, targetExt string) string {
	order := []string{".wav", ".flac", ".aiff", ".aif", ".ogg", ".m4a", ".mp3", ".aac", ".wma", ".opus"}
	rank := func(p string) int {
		ext := strings.ToLower(filepath.Ext(p))
		if strings.EqualFold(ext, targetExt) {
			return -1 // ya en destino: re-encode en sitio
		}
		for i, e := range order {
			if ext == e {
				return i
			}
		}
		return len(order)
	}
	best := paths[0]
	bestRank := rank(paths[0])
	for _, p := range paths[1:] {
		if r := rank(p); r < bestRank || (r == bestRank && p < best) {
			best, bestRank = p, r
		}
	}
	return best
}

// removeSiblings borra los duplicados del mismo nombre (best-effort).
func removeSiblings(paths []string) {
	for _, p := range paths {
		_ = os.Remove(p)
	}
}

// convertInPlace encodes src→dst. When src and dst are the same path the
// encode lands on a temp file that then RENAMES over dst: the staging tree
// hardlinks the project's audio, so truncating in place would corrupt the
// original. For a different destination the temp+rename flow is used anyway
// (atomic, no half-written file left on failure), and the source is removed
// once the rename succeeded.
func (e *Encoder) convertInPlace(ctx context.Context, src, dst string, f Format, bitrate int) error {
	tmp := tmpPathFor(dst)
	if err := e.Convert(ctx, src, tmp, f, bitrate); err != nil {
		os.Remove(tmp)
		return err
	}
	if err := os.Rename(tmp, dst); err != nil {
		os.Remove(tmp)
		return err
	}
	if !strings.EqualFold(src, dst) {
		if err := os.Remove(src); err != nil {
			return fmt.Errorf("eliminando el original %s: %w", filepath.Base(src), err)
		}
	}
	return nil
}

// placeConverted installs a cache hit at dst with the same temp+rename flow
// as a fresh conversion and the same source-removal semantics (src drops only
// when dst is a different file; a same-path dst was replaced by the rename).
func placeConverted(hit, src, dst string) error {
	tmp := tmpPathFor(dst)
	if err := copyFileTo(hit, tmp); err != nil {
		return err
	}
	if err := os.Rename(tmp, dst); err != nil {
		os.Remove(tmp)
		return err
	}
	if !strings.EqualFold(src, dst) {
		return os.Remove(src)
	}
	return nil
}

// tmpPathFor devuelve el nombre temporal para escribir dst sin truncarlo:
// conserva la extensión al FINAL ("X.mvforge-tmp.ogg") porque ffmpeg deduce
// el formato de salida por la extensión del nombre de salida.
func tmpPathFor(dst string) string {
	ext := filepath.Ext(dst)
	return strings.TrimSuffix(dst, ext) + ".mvforge-tmp" + ext
}

// PurgeStats summarizes a PurgeDeadFormats run.
type PurgeStats struct {
	Files int   `json:"files"`
	Bytes int64 `json:"bytes"`
}

// PurgeDeadFormats removes the audio files whose extension the engine will
// never request on the target (it asks for the keepExts extensions) but that
// DO have a sibling with a kept extension — the classic MV repositorio
// duplicado: Theme1.ogg + Theme1.m4a + Theme1.mp3, de los que solo el .ogg
// suena en escritorio. Files without a kept sibling are LEFT ALONE: the
// transcode step rescues them (name → target format) and the audit reports
// them as referenced-but-dead when neither happens.
//
// The returned list holds the purged paths (relative to audioDir) for
// reporting; dryRun counts without deleting.
func PurgeDeadFormats(audioDir string, keepExts []string, dryRun bool) ([]string, PurgeStats) {
	var purged []string
	var st PurgeStats
	if len(keepExts) == 0 {
		return nil, st
	}
	type entry struct {
		path string
		ext  string
		keep bool
	}
	byBase := map[string][]entry{}
	_ = filepath.WalkDir(audioDir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || !d.Type().IsRegular() {
			return nil
		}
		ext := strings.ToLower(filepath.Ext(d.Name()))
		if !extIn(AudioExts, ext) {
			return nil
		}
		// clave por CARPETA+nombre: bgm/A.m4a solo se purga si su hermano
		// bgm/A.ogg existe — un se/A.ogg de otra carpeta NO lo cubre
		key := filepath.Dir(p) + string(filepath.Separator) + strings.TrimSuffix(d.Name(), filepath.Ext(d.Name()))
		byBase[key] = append(byBase[key], entry{path: p, ext: ext, keep: extIn(keepExts, ext)})
		return nil
	})
	var names []string
	for base := range byBase {
		names = append(names, base)
	}
	sort.Strings(names) // determinista
	for _, base := range names {
		entries := byBase[base]
		hasKept := false
		for _, e := range entries {
			if e.keep {
				hasKept = true
				break
			}
		}
		if !hasKept {
			continue
		}
		for _, e := range entries {
			if e.keep {
				continue
			}
			rel, _ := filepath.Rel(audioDir, e.path)
			purged = append(purged, filepath.ToSlash(rel))
			if fi, err := os.Stat(e.path); err == nil {
				st.Bytes += fi.Size()
			}
			st.Files++
			if !dryRun {
				os.Remove(e.path)
			}
		}
	}
	return purged, st
}

func extIn(exts []string, ext string) bool {
	for _, e := range exts {
		if strings.EqualFold(e, ext) {
			return true
		}
	}
	return false
}

func tailN(s string, n int) string {
	lines := strings.Split(strings.TrimSpace(s), "\n")
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	return strings.Join(lines, " | ")
}

// copyFileTo copia src a dst (permisos 0644, dst recién creado).
func copyFileTo(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	defer out.Close()
	_, err = out.ReadFrom(in)
	return err
}
