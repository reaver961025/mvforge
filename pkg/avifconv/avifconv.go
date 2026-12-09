// Package avifconv converts PNG/JPG images to AVIF using the avifenc
// binaries vendored under third_party/avifenc/<platform>/.
//
// The vendored bundle carries avifenc plus the shared libraries it needs
// (built against Ubuntu 22.04 / glibc 2.35 so it runs on any newer distro);
// on Linux the binary is executed with LD_LIBRARY_PATH pointing at the
// bundled lib/ directory. Conversions flow through a persistent cache
// (pkg/convcache) keyed by source hash + quality + effort + avifenc
// version, so repeated builds reuse the encoded output.
package avifconv

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/reaver961025/mvforge/pkg/convcache"
)

// Binary represents a vendored avifenc installation.
type Binary struct {
	// Dir is the platform directory (contains avifenc[.exe] and lib/).
	Dir string
	// GOOS/GOArch describe the target ("linux"/"amd64").
	GOOS   string
	GOArch string
}

// Options controls a single conversion.
type Options struct {
	// Quality 0..100 (avifenc -q). 100 is near-lossless.
	Quality int
	// Effort 0..10 (avifenc -s): 0 slowest/best, 10 fastest.
	Effort int
	// Chroma: "" (auto), "444", "422" or "420".
	Chroma string
}

// DefaultChroma picks the subsampling from quality: high quality keeps 4:4:4.
func DefaultChroma(quality int) string {
	if quality >= 90 {
		return "444"
	}
	return "420"
}

// ErrNoBinary is returned when the vendored avifenc cannot be located.
var ErrNoBinary = errors.New("avifconv: no se encontró el binario avifenc vendorizado (third_party/avifenc)")

// PlatformDir returns the directory name for a platform, e.g. "linux-amd64".
func PlatformDir(goos, goarch string) string {
	if goos == "windows" {
		goos = "windows"
	}
	return goos + "-" + goarch
}

// Find locates the vendored avifenc for goos/goarch. Search order:
// $MVFORGE_THIRD_PARTY/avifenc/<plat>, ./third_party/avifenc/<plat>,
// <exe dir>/third_party/avifenc/<plat> and two levels up (repo layout).
func Find(goos, goarch string) (*Binary, error) {
	name := "avifenc"
	if goos == "windows" {
		name = "avifenc.exe"
	}
	plat := PlatformDir(goos, goarch)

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

	for _, r := range roots {
		dir := filepath.Join(r, "avifenc", plat)
		// absoluta: en windows el comando corre con cmd.Dir=b.Dir y una
		// ruta relativa no resolvería desde el nuevo cwd
		if abs, err := filepath.Abs(dir); err == nil {
			dir = abs
		}
		exe := filepath.Join(dir, name)
		if st, err := os.Stat(exe); err == nil && st.Mode().IsRegular() {
			return &Binary{Dir: dir, GOOS: goos, GOArch: goarch}, nil
		}
	}
	return nil, ErrNoBinary
}

// ExePath returns the full path to the avifenc executable.
func (b *Binary) ExePath() string {
	name := "avifenc"
	if b.GOOS == "windows" {
		name = "avifenc.exe"
	}
	return filepath.Join(b.Dir, name)
}

// command builds the exec.Cmd for a conversion, wiring the bundled lib dir.
func (b *Binary) command(ctx context.Context, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, b.ExePath(), args...)
	if b.GOOS == "linux" || b.GOOS == "" {
		libDir := filepath.Join(b.Dir, "lib")
		if st, err := os.Stat(libDir); err == nil && st.IsDir() {
			cmd.Env = append(os.Environ(), "LD_LIBRARY_PATH="+libDir)
		}
	} else if b.GOOS == "windows" {
		// DLLs sit next to the exe; avifenc.exe finds them via the working dir.
		cmd.Dir = b.Dir
	}
	return cmd
}

// Version returns the avifenc version string.
func (b *Binary) Version(ctx context.Context) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	out, err := b.command(ctx, "--version").CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("avifconv: avifenc --version: %w: %s", err, strings.TrimSpace(string(out)))
	}
	return strings.TrimSpace(string(out)), nil
}

// QualityToQuantizer maps a 0..100 quality to the libaom quantizer scale.
func QualityToQuantizer(q int) int { return qualityToQuantizer(q) }

// qualityToQuantizer maps a 0..100 quality to the libaom quantizer scale
// (0 = lossless, 63 = worst). q=100 -> 0, q=0 -> 63.
func qualityToQuantizer(q int) int {
	if q < 0 {
		q = 0
	}
	if q > 100 {
		q = 100
	}
	qp := (63*(100-q) + 50) / 100
	if qp < 0 {
		return 0
	}
	if qp > 63 {
		return 63
	}
	return qp
}

// Convert encodes src to dst using the given options. dst gets a .avif
// suffix if it has no extension.
func (b *Binary) Convert(ctx context.Context, src, dst string, o Options) error {
	if o.Quality < 0 || o.Quality > 100 {
		return fmt.Errorf("avifconv: quality %d fuera de rango 0..100", o.Quality)
	}
	if o.Effort < 0 || o.Effort > 10 {
		o.Effort = 4
	}
	chroma := o.Chroma
	if chroma == "" {
		chroma = DefaultChroma(o.Quality)
	}
	if ext := strings.ToLower(filepath.Ext(dst)); ext == "" {
		dst += ".avif"
	}

	qp := qualityToQuantizer(o.Quality)
	args := []string{
		"--min", fmt.Sprint(qp),
		"--max", fmt.Sprint(qp),
		"--minalpha", fmt.Sprint(qp),
		"--maxalpha", fmt.Sprint(qp),
		"-s", fmt.Sprint(o.Effort),
		"-y", chroma,
		src, dst,
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()
	out, err := b.command(ctx, args...).CombinedOutput()
	if err != nil {
		os.Remove(dst)
		return fmt.Errorf("avifconv: %s: %w: %s", filepath.Base(src), err, tailLines(string(out), 6))
	}
	st, err := os.Stat(dst)
	if err != nil || st.Size() == 0 {
		os.Remove(dst)
		return fmt.Errorf("avifconv: salida vacía para %s", filepath.Base(src))
	}
	return nil
}

func tailLines(s string, n int) string {
	lines := strings.Split(strings.TrimSpace(s), "\n")
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	return strings.Join(lines, " | ")
}

// Result records one conversion.
type Result struct {
	Src, Dst  string
	OrigBytes int64
	NewBytes  int64
	Subfolder string // img/<subfolder>/… of Src
	Quality   int
	Err       error
	Duration  time.Duration
	CacheHit  bool // sirvió el caché de conversiones (no se codificó)
}

type job struct {
	idx  int
	path string
}

// ConvertTree converts every PNG/JPG under imgDir into an .avif next to it.
// qualityFor receives the path relative to imgDir ("pictures/Scene1.png")
// and returns the quality to use. Existing .avif files are skipped (reported
// with no error). Conversion runs with parallelism workers; origDelete
// controls whether the source PNG/JPG is removed after success.
//
// cache (optional) persiste las conversiones entre builds: un hit copia el
// .avif anterior sin volver a codificar y CacheHit refleja el ahorro.
func (b *Binary) ConvertTree(ctx context.Context, imgDir string, parallelism int, effort int, qualityFor func(rel string) int, origDelete bool, cache *convcache.Cache) ([]Result, error) {
	var encVer string
	if cache != nil {
		// la versión del codificador entra en la clave: una versión nueva
		// puede cambiar el bitstream aunque calidad/effort repitan
		if v, err := b.Version(ctx); err == nil {
			encVer = v
		} else {
			encVer = "unknown"
		}
	}
	if parallelism < 1 {
		parallelism = runtime.NumCPU()
	}
	var files []string
	err := filepath.WalkDir(imgDir, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.Type().IsRegular() {
			e := strings.ToLower(filepath.Ext(p))
			if e == ".png" || e == ".jpg" || e == ".jpeg" {
				files = append(files, p)
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}

	results := make([]Result, len(files))
	jobs := make(chan job)
	var wg sync.WaitGroup
	for w := 0; w < parallelism; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := range jobs {
				results[j.idx] = b.convertOne(ctx, imgDir, j.path, effort, qualityFor, origDelete, cache, encVer)
			}
		}()
	}
	for i, f := range files {
		jobs <- job{idx: i, path: f}
	}
	close(jobs)
	wg.Wait()
	return results, nil
}

func (b *Binary) convertOne(ctx context.Context, imgDir, p string, effort int, qualityFor func(rel string) int, origDelete bool, cache *convcache.Cache, encVer string) Result {
	rel, _ := filepath.Rel(imgDir, p)
	dst := strings.TrimSuffix(p, filepath.Ext(p)) + ".avif"
	r := Result{Src: p, Dst: dst, Subfolder: subfolder(rel), Quality: qualityFor(filepath.ToSlash(rel))}
	if st, err := os.Stat(p); err == nil {
		r.OrigBytes = st.Size()
	}
	if _, err := os.Stat(dst); err == nil { // already converted: skip
		if st, err := os.Stat(dst); err == nil {
			r.NewBytes = st.Size()
			r.CacheHit = true // ya convertido en este árbol: no hace falta codificar
		}
		return r
	}
	t0 := time.Now()
	// caché de conversiones: la misma imagen+parámetros ya codificada en un
	// build anterior se copia sin gastar CPU
	if cache != nil {
		if srcHash, err := convcache.HashFile(p); err == nil {
			k := convcache.Key{Kind: "avif", SrcHash: srcHash,
				Params: fmt.Sprintf("q=%d;e=%d", r.Quality, effort), Encoder: encVer}
			if hit, _ := cache.Get(k); hit != "" {
				if err := copyFileTo(hit, dst); err == nil {
					if st, err := os.Stat(dst); err == nil {
						r.NewBytes = st.Size()
					}
					r.CacheHit = true
					if origDelete {
						os.Remove(p)
					}
					r.Duration = time.Since(t0)
					return r
				}
			}
		}
	}
	if err := b.Convert(ctx, p, dst, Options{Quality: r.Quality, Effort: effort}); err != nil {
		r.Err = err
		return r
	}
	if st, err := os.Stat(dst); err == nil {
		r.NewBytes = st.Size()
	}
	// alimentar el caché solo con conversiones nuevas (hit fallido = no
	// ensuciar)
	if cache != nil && !r.CacheHit {
		if srcHash, err := convcache.HashFile(p); err == nil {
			k := convcache.Key{Kind: "avif", SrcHash: srcHash,
				Params: fmt.Sprintf("q=%d;e=%d", r.Quality, effort), Encoder: encVer}
			_ = cache.Put(k, dst, p) // fallo de caché no rompe el build
		}
	}
	if origDelete {
		os.Remove(p)
	}
	r.Duration = time.Since(t0)
	return r
}

// copyFileTo copia src a dst con permisos 0644 (dst recién creado).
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

func subfolder(rel string) string {
	if i := strings.Index(rel, string(filepath.Separator)); i > 0 {
		return rel[:i]
	}
	if i := strings.Index(rel, "/"); i > 0 {
		return rel[:i]
	}
	return ""
}
