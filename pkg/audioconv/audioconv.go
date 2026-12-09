// Package audioconv converts WAV game audio to OGG Opus, mirroring the AVIF
// image step: WAV files are the largest remaining payload in typical MV
// releases (uncompressed PCM), and Opus in OGG is played by WebAudio in every
// modern browser and by the taurin runtime.
//
// Encoder discovery: the vendored third_party/audioconv binary takes
// precedence (the repo ships a statically linked opusenc — opus-tools 0.2 +
// libopus 1.5.2, BSD licenses, no glibc dependency — plus the official
// opus-tools 0.2 win32 build for Windows users, libopus 1.3, BSD); the
// system PATH (opusenc, then ffmpeg with libopus) is the fallback. When no
// encoder is available the step is skipped with a warning — the pipeline
// never fails because of it.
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

// Find discovers an encoder: vendored third_party/audioconv binary first,
// then the system PATH. opusenc is preferred (single-purpose, static-friendly);
// ffmpeg needs libopus support, which the command verifies by usage.
func Find() (*Encoder, error) {
	return FindFor(runtime.GOOS)
}

// FindFor is Find parameterized by the host OS so both binary name variants
// (opusenc / opusenc.exe) are testable from any platform.
func FindFor(goos string) (*Encoder, error) {
	name := "opusenc"
	if goos == "windows" {
		name = "opusenc.exe"
	}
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
		for _, cand := range []string{name, "ffmpeg", "ffmpeg.exe"} {
			p := filepath.Join(r, "audioconv", cand)
			if st, err := os.Stat(p); err == nil && st.Mode().IsRegular() {
				kind := "opusenc"
				if strings.HasPrefix(cand, "ffmpeg") {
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
	}
	if p, err := exec.LookPath("opusenc"); err == nil {
		return &Encoder{Kind: "opusenc", Path: p}, nil
	}
	if p, err := exec.LookPath("ffmpeg"); err == nil {
		return &Encoder{Kind: "ffmpeg", Path: p}, nil
	}
	return nil, fmt.Errorf("audioconv: no hay codificador (third_party/audioconv/opusenc|ffmpeg, opusenc o ffmpeg en el PATH)")
}

// Name is a human-readable identity line.
func (e *Encoder) Name() string {
	return e.Kind + " (" + e.Path + ")"
}

// Convert encodes one file to OGG Opus at 96 kbit/s (transparent enough for
// game BGM/SE and typically 20-40x smaller than the PCM source).
func (e *Encoder) Convert(ctx context.Context, src, dst string) error {
	var cmd *exec.Cmd
	switch e.Kind {
	case "opusenc":
		cmd = exec.CommandContext(ctx, e.Path, "--bitrate", "96", src, dst)
	default: // ffmpeg
		cmd = exec.CommandContext(ctx, e.Path, "-y", "-loglevel", "error",
			"-i", src, "-c:a", "libopus", "-b:a", "96k", dst)
	}
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("%s: %w: %s", filepath.Base(src), err, tailN(string(out), 3))
	}
	return nil
}

// ConvertTree converts every .wav under audioDir to .ogg (same base name).
// With dryRun the original files are left untouched and results are skipped
// candidates; otherwise each source WAV is removed after a successful
// conversion (callers pass a staged copy, never the user project).
//
// cache (optional) persiste las conversiones entre builds: un hit copia el
// .ogg anterior sin volver a codificar y CacheHit refleja el ahorro.
func (e *Encoder) ConvertTree(ctx context.Context, audioDir string, parallelism int, dryRun bool, cache *convcache.Cache) ([]Result, error) {
	var encVer string
	if cache != nil {
		// el codificador entra en la clave: cambiar opusenc→ffmpeg o la
		// versión cambia el bitstream
		encVer = e.Kind
	}
	var srcs []string
	_ = filepath.WalkDir(audioDir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || !d.Type().IsRegular() {
			return nil
		}
		if strings.EqualFold(filepath.Ext(d.Name()), ".wav") {
			srcs = append(srcs, p)
		}
		return nil
	})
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
				dst := strings.TrimSuffix(src, filepath.Ext(src)) + ".ogg"
				r := Result{Src: src, Dst: dst}
				if st, err := os.Stat(src); err == nil {
					r.OrigBytes = st.Size()
				}
				// ya convertido: conservar el WAV es redundante, pero por
				// seguridad solo se omite en dry-run
				if _, err := os.Stat(dst); err == nil {
					r.Skipped = true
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
				// caché de conversiones: mismo WAV+bitrate ya codificado
				// en un build anterior → copia sin gastar CPU
				if cache != nil {
					if srcHash, err := convcache.HashFile(src); err == nil {
						k := convcache.Key{Kind: "opus", SrcHash: srcHash,
							Params: "br=" + convcache.DefaultOpusBitrate, Encoder: encVer}
						if hit, _ := cache.Get(k); hit != "" {
							if err := copyFileTo(hit, dst); err == nil {
								if st, err := os.Stat(dst); err == nil {
									r.NewBytes = st.Size()
								}
								r.CacheHit = true
								if err := os.Remove(src); err != nil {
									r.Err = fmt.Errorf("eliminando el WAV original: %w", err)
								}
								results[i] = r
								continue
							}
						}
					}
				}
				if err := e.Convert(ctx, src, dst); err != nil {
					r.Err = err
					results[i] = r
					errMu.Lock()
					if firstErr == nil {
						firstErr = err
					}
					errMu.Unlock()
					continue
				}
				if st, err := os.Stat(dst); err == nil {
					r.NewBytes = st.Size()
				}
				// alimentar el caché con conversiones nuevas
				if cache != nil {
					if srcHash, err := convcache.HashFile(src); err == nil {
						k := convcache.Key{Kind: "opus", SrcHash: srcHash,
							Params: "br=" + convcache.DefaultOpusBitrate, Encoder: encVer}
						_ = cache.Put(k, dst, src) // fallo de caché no rompe el build
					}
				}
				if err := os.Remove(src); err != nil {
					r.Err = fmt.Errorf("eliminando el WAV original: %w", err)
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
