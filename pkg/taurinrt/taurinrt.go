// Package taurinrt manages the vendored taurin runtime binaries: locating
// the prebuilt executable for a target platform (third_party/taurin-bin/),
// verifying checksums, and copying it into a release with the libraries it
// needs (libdav1d for the AVIF transcoding on Linux).
package taurinrt

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

// ErrNotFound is returned when no runtime binary exists for a platform.
var ErrNotFound = errors.New("taurinrt: binario del runtime no encontrado en third_party/taurin-bin (compílalo con scripts/build_taurin_<plat>.sh)")

// Runtime describes a platform runtime bundle.
type Runtime struct {
	// Platform: "linux" or "windows".
	Platform string
	// Dir is the bundle directory (third_party/taurin-bin/<platform>/).
	Dir string
}

// ExeName returns the executable file name for the platform.
func ExeName(platform string) string {
	if platform == "windows" {
		return "taurin.exe"
	}
	return "taurin"
}

// Find locates the prebuilt runtime for platform using the same search
// roots as avifconv (env, ./third_party, exe-relative).
func Find(platform string) (*Runtime, error) {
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
		dir := filepath.Join(r, "taurin-bin", platform)
		exe := filepath.Join(dir, ExeName(platform))
		if st, err := os.Stat(exe); err == nil && st.Mode().IsRegular() {
			return &Runtime{Platform: platform, Dir: dir}, nil
		}
	}
	return nil, ErrNotFound
}

// ExePath is the full path of the runtime executable.
func (r *Runtime) ExePath() string {
	return filepath.Join(r.Dir, ExeName(r.Platform))
}

// SHA256 returns the executable checksum.
func (r *Runtime) SHA256() (string, error) {
	f, err := os.Open(r.ExePath())
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// Install copies the runtime into dstDir with the launch name launchName
// (usually the sanitized game title). For Linux it also copies lib/ with
// libdav1d.so.7 (needed by the rpath $ORIGIN/lib used at build time).
// It returns the path of the installed executable.
func (r *Runtime) Install(dstDir, launchName string) (string, error) {
	if err := os.MkdirAll(dstDir, 0o755); err != nil {
		return "", err
	}
	name := launchName
	if r.Platform == "windows" {
		if !strings.HasSuffix(strings.ToLower(name), ".exe") {
			name += ".exe"
		}
	}
	dst := filepath.Join(dstDir, name)
	if err := copyFile(r.ExePath(), dst, 0o755); err != nil {
		return "", fmt.Errorf("taurinrt: %w", err)
	}
	if r.Platform == "linux" {
		srcLib := filepath.Join(r.Dir, "lib")
		if st, err := os.Stat(srcLib); err == nil && st.IsDir() {
			_ = filepath.WalkDir(srcLib, func(p string, d os.DirEntry, err error) error {
				if err != nil || !d.Type().IsRegular() {
					return nil
				}
				rel, _ := filepath.Rel(srcLib, p)
				target := filepath.Join(dstDir, "lib", rel)
				os.MkdirAll(filepath.Dir(target), 0o755)
				return copyFile(p, target, 0o644)
			})
		}
	}
	if r.Platform == "windows" {
		// DLLs auxiliares (WebView2Loader.dll) junto al exe.
		dlls, _ := filepath.Glob(filepath.Join(r.Dir, "*.dll"))
		for _, dll := range dlls {
			if err := copyFile(dll, filepath.Join(dstDir, filepath.Base(dll)), 0o644); err != nil {
				return "", fmt.Errorf("taurinrt: %w", err)
			}
		}
	}
	return dst, nil
}

// NeedsDav1d reports whether the platform bundle expects libdav1d.so.7.
// (Only Linux: the AVIF transcoder is linked there.)
func NeedsDav1d(platform string) bool { return platform != "windows" }

func copyFile(src, dst string, perm os.FileMode) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	tmp := dst + ".tmp"
	out, err := os.OpenFile(tmp, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, perm)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		os.Remove(tmp)
		return err
	}
	if err := out.Close(); err != nil {
		os.Remove(tmp)
		return err
	}
	return os.Rename(tmp, dst)
}

// CurrentPlatform returns the canonical platform name for GOOS.
func CurrentPlatform() string {
	if runtime.GOOS == "windows" {
		return "windows"
	}
	return "linux"
}
