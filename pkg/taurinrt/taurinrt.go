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

// Runtime engines: wry uses the system WebView (WebView2, WKWebView,
// WebKitGTK); cef bundles its own Chromium build (Tauri 3.0
// tauri-runtime-cef). The cef flavor lives beside the wry binary as
// taurin-cef / taurin-cef.exe and needs a CEF distribution next to it.
const (
	EngineWry = "wry"
	EngineCef = "cef"
)

// ValidEngine reports whether engine is a known runtime flavor.
func ValidEngine(engine string) bool {
	return engine == EngineWry || engine == EngineCef
}

// Runtime describes a platform runtime bundle.
type Runtime struct {
	// Platform: "linux" or "windows".
	Platform string
	// Dir is the bundle directory (third_party/taurin-bin/<platform>/).
	Dir string
	// Engine is the runtime flavor: "wry" (default) or "cef".
	Engine string
	// CefDir is the CEF distribution to install next to the executable
	// (only meaningful with Engine == "cef").
	CefDir string
}

// ExeName returns the executable file name for the platform (wry flavor).
func ExeName(platform string) string {
	return ExeNameFor(platform, EngineWry)
}

// ExeNameFor returns the executable file name for the platform and engine.
func ExeNameFor(platform, engine string) string {
	base := "taurin"
	if engine == EngineCef {
		base = "taurin-cef"
	}
	if platform == "windows" {
		return base + ".exe"
	}
	return base
}

// Find locates the prebuilt wry runtime for platform using the same search
// roots as avifconv (env, ./third_party, exe-relative).
func Find(platform string) (*Runtime, error) {
	return FindEngine(platform, EngineWry)
}

// FindEngine locates the prebuilt runtime for the given engine flavor.
func FindEngine(platform, engine string) (*Runtime, error) {
	for _, r := range searchRoots() {
		dir := filepath.Join(r, "taurin-bin", platform)
		exe := filepath.Join(dir, ExeNameFor(platform, engine))
		if st, err := os.Stat(exe); err == nil && st.Mode().IsRegular() {
			return &Runtime{Platform: platform, Dir: dir, Engine: engine}, nil
		}
	}
	if engine == EngineCef {
		return nil, fmt.Errorf("taurinrt: binario cef no vendorizado en third_party/taurin-bin/%s/%s (compílalo con scripts/build_taurin_cef_%s.sh)",
			platform, ExeNameFor(platform, engine), platform)
	}
	return nil, ErrNotFound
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

// ValidateCefBundle checks that dir looks like a complete CEF distribution
// for the platform (the Chromium files the cef runtime loads at startup).
// Acepta dos layouts: el bundle plano (icudtl.dat, libcef.*, *.pak junto al
// ejecutable, el formato histórico de [runtime] cef_dir) y el layout oficial
// de la distribución binaria de CEF (Release/ + Resources/, el que vendoriza
// pkg/cefvendor y publica cef-builds).
func ValidateCefBundle(dir, platform string) error {
	lib := "libcef.so"
	elf := ""
	if platform == "windows" {
		lib = "libcef.dll"
		elf = "chrome_elf.dll"
	}
	// layout oficial: Release/ (binarios) + Resources/ (*.pak, locales/…)
	rel := filepath.Join(dir, "Release")
	res := filepath.Join(dir, "Resources")
	if isDir(rel) && isDir(res) {
		var missing []string
		missingFile(rel, lib, &missing)
		if platform == "windows" {
			missingFile(rel, elf, &missing)
		}
		if !fileIn(rel, "icudtl.dat") && !fileIn(res, "icudtl.dat") {
			missing = append(missing, "icudtl.dat")
		}
		if len(globFiles(rel, "*.pak")) == 0 && len(globFiles(res, "*.pak")) == 0 {
			missing = append(missing, "*.pak (recursos de CEF)")
		}
		if len(missing) > 0 {
			return fmt.Errorf("taurinrt: %s no es una distribución CEF completa de %s; falta en Release//Resources/: %s",
				dir, platform, strings.Join(missing, ", "))
		}
		return nil
	}
	// bundle plano junto al ejecutable
	need := []string{"icudtl.dat", lib}
	var missing []string
	for _, n := range need {
		if st, err := os.Stat(filepath.Join(dir, n)); err != nil || st.IsDir() {
			missing = append(missing, n)
		}
	}
	if elf != "" {
		if st, err := os.Stat(filepath.Join(dir, elf)); err != nil || st.IsDir() {
			missing = append(missing, elf)
		}
	}
	if paks, _ := filepath.Glob(filepath.Join(dir, "*.pak")); len(paks) == 0 {
		missing = append(missing, "*.pak (recursos de CEF)")
	}
	if len(missing) > 0 {
		return fmt.Errorf("taurinrt: %s no parece una distribución CEF completa de %s; falta: %s",
			dir, platform, strings.Join(missing, ", "))
	}
	return nil
}

// CefSourceDirs returns the source directories to copy into a release: the
// official distribution layout contributes Release/ + Resources/ (merged
// next to the launcher), a flat bundle is the directory itself.
func CefSourceDirs(dir string) []string {
	rel := filepath.Join(dir, "Release")
	res := filepath.Join(dir, "Resources")
	if isDir(rel) && isDir(res) {
		return []string{rel, res}
	}
	return []string{dir}
}

func isDir(p string) bool {
	st, err := os.Stat(p)
	return err == nil && st.IsDir()
}

func fileIn(dir, name string) bool {
	st, err := os.Stat(filepath.Join(dir, name))
	return err == nil && !st.IsDir()
}

func missingFile(dir, name string, missing *[]string) {
	if !fileIn(dir, name) {
		*missing = append(*missing, name)
	}
}

func globFiles(dir, pattern string) []string {
	m, _ := filepath.Glob(filepath.Join(dir, pattern))
	return m
}

// ExePath is the full path of the runtime executable.
func (r *Runtime) ExePath() string {
	return filepath.Join(r.Dir, ExeNameFor(r.Platform, r.Engine))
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
	if r.Engine == EngineCef && r.CefDir != "" {
		// la distribución CEF (libcef, *.pak, locales/…) vive junto al
		// ejecutable: el runtime cef la carga al arrancar. El layout oficial
		// de la distribución aporta Release/ + Resources/ — se fusionan.
		for _, src := range CefSourceDirs(r.CefDir) {
			if err := copyTree(src, dstDir); err != nil {
				return "", fmt.Errorf("taurinrt: instalando el bundle CEF: %w", err)
			}
		}
	}
	return dst, nil
}

// copyTree copies every regular file under src into dst preserving the
// relative layout (used for the CEF distribution: top-level resources plus
// subdirectories like locales/ or swiftshader/).
func copyTree(src, dst string) error {
	return filepath.WalkDir(src, func(p string, d os.DirEntry, err error) error {
		if err != nil || !d.Type().IsRegular() {
			return nil
		}
		rel, err := filepath.Rel(src, p)
		if err != nil {
			return err
		}
		target := filepath.Join(dst, rel)
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		return copyFile(p, target, 0o644)
	})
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
