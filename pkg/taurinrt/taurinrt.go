// Package taurinrt manages the vendored taurin runtime binaries: locating
// the prebuilt executables for a target platform (third_party/taurin-bin/),
// verifying checksums, and copying them into a release with the files they
// need.
//
// Engines:
//   - wry: the system WebView (taurin: WebView2 on Windows, WebKitGTK on
//     Linux) plus, on Linux, lib/libdav1d.so.7 for AVIF transcoding;
//   - cef: an embedded Chromium (official CEF distribution, no compile
//     needed). The launcher is the prebuilt cefsimple/cefclient binary
//     published by the CEF project itself; the Chromium resources
//     (libcef.*, icudtl.dat, *.pak, locales/) are installed next to it
//     from [runtime] cef_dir or the CEF distribution vendored in the repo
//     (third_party/cef/packages, pkg/cefvendor).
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
var ErrNotFound = errors.New("taurinrt: binario del runtime no encontrado en third_party/taurin-bin (descárgalo de https://github.com/reaver961025/mvforge/releases)")

// Runtime engines. wry uses the system WebView (taurin); cef bundles its own
// Chromium (official CEF distribution + its prebuilt launcher).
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

// Find locates the prebuilt wry runtime for platform using the shared search
// roots (env, ./third_party, exe-relative; see pkg/thirdparty).
func Find(platform string) (*Runtime, error) {
	return FindEngine(platform, EngineWry)
}

// FindEngine locates the prebuilt runtime for the given engine flavor.
func FindEngine(platform, engine string) (*Runtime, error) {
	for _, r := range thirdpartyRoots() {
		dir := filepath.Join(r, "taurin-bin", platform)
		exe := filepath.Join(dir, ExeNameFor(platform, engine))
		if st, err := os.Stat(exe); err == nil && st.Mode().IsRegular() {
			// absoluta: el pipeline puede cambiar de cwd (packager usa
			// cmd.Dir) y una raíz relativa dejaría de resolver
			if abs, err := filepath.Abs(dir); err == nil {
				dir = abs
			}
			return &Runtime{Platform: platform, Dir: dir, Engine: engine}, nil
		}
	}
	return nil, ErrNotFound
}

// thirdpartyRoots returns the third_party search roots in priority order.
func thirdpartyRoots() []string {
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
		if elf != "" {
			missingFile(rel, elf, &missing)
		}
		if !fileIn(rel, "icudtl.dat") && !fileIn(res, "icudtl.dat") {
			missing = append(missing, "icudtl.dat")
		}
		if len(globFiles(rel, "*.pak")) == 0 && len(globFiles(res, "*.pak")) == 0 {
			missing = append(missing, "*.pak (recursos de CEF)")
		}
		if len(missing) > 0 {
			return fmt.Errorf("taurinrt: %s no es una distribución CEF completa de %s; falta en Release/ y/o Resources/: %s",
				dir, platform, strings.Join(missing, ", "))
		}
		return nil
	}
	// bundle plano junto al ejecutable
	var miss []string
	for _, n := range []string{"icudtl.dat", lib} {
		if st, err := os.Stat(filepath.Join(dir, n)); err != nil || st.IsDir() {
			miss = append(miss, n)
		}
	}
	if elf != "" {
		if st, err := os.Stat(filepath.Join(dir, elf)); err != nil || st.IsDir() {
			miss = append(miss, elf)
		}
	}
	if paks, _ := filepath.Glob(filepath.Join(dir, "*.pak")); len(paks) == 0 {
		miss = append(miss, "*.pak (recursos de CEF)")
	}
	if len(miss) > 0 {
		return fmt.Errorf("taurinrt: %s no parece una distribución CEF completa de %s; falta: %s",
			dir, platform, strings.Join(miss, ", "))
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

// LaunchArgs returns the flags a launcher (start.sh/start.bat, .deb
// wrapper, desktop entry) must pass to the runtime executable.
//
// La URL file:// lleva la ruta ABSOLUTA del juego en runtime: en una URL
// file:// lo que sigue a file:// se interpreta como host, no como ruta —
// file://www/index.html significa "host www" y Chromium la rechaza con
// ERR_INVALID_URL (la forma correcta es file:///<ruta-absoluta>, tres
// barras). Todos los consumidores sh (start.sh, AppRun, .deb) hacen cd al
// directorio del juego antes del exec, así que $PWD ya es el directorio del
// juego al expandirse; el .bat usa %GAMEDIR% (LauncherScript lo define a
// partir de %~dp0, con las barras normalizadas a /). Rutas relativas del
// staging jamás: el pack se descomprime donde quiera el jugador.
//
// --cache-path apunta a userdata/ dentro del release (SeedCefWindowPrefs
// deja ahí el "Local State" con la resolución del juego): cefclient lo lee
// al arrancar y abre la ventana con el tamaño del juego (sus lanzadores
// oficiales miden 800x600 fijos y no aceptan ningún switch de tamaño —
// la única vía sin recompilar es la preferencia cefclient.window_restore).
// Sin cache también se perderían los datos web del juego (localStorage)
// entre sesiones, así que el flag aporta persistencia además del tamaño.
// cefsimple (linux) ignora el flag sin daño.
func (r *Runtime) LaunchArgs() []string {
	if r.Engine != EngineCef {
		return nil
	}
	// cefsimple/cefclient: cargar file:// de www/ y dejar que el juego lea
	// data/*.json, img/ y audio/ por XHR desde file:// (el patrón MV).
	if r.Platform == "windows" {
		return []string{
			"--no-sandbox",
			"--allow-universal-access-from-files",
			`--cache-path="%GAMEDIR%/userdata"`,
			`--url="file:///%GAMEDIR:\=/%www/index.html"`,
		}
	}
	return []string{
		"--no-sandbox",
		"--allow-universal-access-from-files",
		`--cache-path="$PWD/userdata"`,
		`--url="file://$PWD/www/index.html"`,
	}
}

// SeedCefWindowPrefs writes <releaseDir>/userdata/Local State with the
// cefclient.window_restore preference (state normal + bounds w×h): the
// Windows CEF launcher (cefclient) restores those bounds at startup and
// opens the game window at the game's own resolution instead of its
// hardcoded 800x600. Clamped to the display work area by cefclient itself.
// Harmless for launchers without window-restore (cefsimple): an unused
// preference. The JSON nests "cefclient.window_restore" because Chromium
// pref stores split dotted key paths into nested objects.
func SeedCefWindowPrefs(releaseDir string, width, height int) error {
	dir := filepath.Join(releaseDir, "userdata")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("taurinrt: seed cef window prefs: %w", err)
	}
	seed := fmt.Sprintf(`{"cefclient":{"window_restore":{"state":"normal",`+
		`"bounds":{"x":0,"y":0,"w":%d,"h":%d}}}}`+"\n", width, height)
	path := filepath.Join(dir, "Local State")
	prev, err := os.ReadFile(path)
	if err == nil && string(prev) == seed {
		return nil // idempotente
	}
	if err := os.WriteFile(path, []byte(seed), 0o644); err != nil {
		return fmt.Errorf("taurinrt: seed cef window prefs: %w", err)
	}
	return nil
}

// LauncherScript renders the platform launcher that starts the installed
// executable (named exeFile) with the engine's launch arguments.
func (r *Runtime) LauncherScript(exeFile string) string {
	args := strings.Join(r.LaunchArgs(), " ")
	if r.Platform == "linux" {
		// || exit 1: si el cd falla, $PWD apuntaría a otro sitio y la URL
		// file://$PWD/... sería falsa — mejor no arrancar.
		return "#!/bin/sh\n# Lanzador generado por mvforge — runtime " + r.Engine + "\ncd \"$(dirname \"$0\")\" || exit 1\nexec ./" + exeFile + " " + args + " \"$@\"\n"
	}
	// windows: la URL del engine referencia %GAMEDIR% (barras / para que
	// la file:// sea válida), definido a partir de %~dp0.
	if strings.Contains(args, "%GAMEDIR") {
		return "@echo off\nrem Lanzador generado por mvforge - runtime " + r.Engine + "\nsetlocal\ncd /d \"%~dp0\"\nset \"GAMEDIR=%~dp0\"\n" + exeFile + " " + args + " %*\nendlocal\n"
	}
	return "@echo off\nrem Lanzador generado por mvforge - runtime " + r.Engine + "\nsetlocal\ncd /d \"%~dp0\"\n" + exeFile + " " + args + " %*\nendlocal\n"
}

// Install copies the runtime into dstDir with the launch name launchName
// (usually the sanitized game title). For wry/Linux it also copies lib/
// (libdav1d.so.7, rpath $ORIGIN/lib); for cef the Chromium resources are
// installed next to the launcher so it finds them on startup.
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
	switch {
	case r.Engine == EngineCef:
		// la distribución CEF (libcef, *.pak, locales/…) vive junto al
		// ejecutable: el lanzador la carga al arrancar. El layout oficial
		// de la distribución aporta Release/ + Resources/ — se fusionan.
		if r.CefDir != "" {
			for _, src := range CefSourceDirs(r.CefDir) {
				if err := copyTree(src, dstDir); err != nil {
					return "", fmt.Errorf("taurinrt: instalando el bundle CEF: %w", err)
				}
			}
		}
	case r.Platform == "linux" && r.Engine == EngineWry:
		srcLib := filepath.Join(r.Dir, "lib")
		if isDir(srcLib) {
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
	default:
		// wry/windows: DLLs auxiliares (WebView2Loader.dll) junto al exe.
		dlls, _ := filepath.Glob(filepath.Join(r.Dir, "*.dll"))
		for _, dll := range dlls {
			if err := copyFile(dll, filepath.Join(dstDir, filepath.Base(dll)), 0o644); err != nil {
				return "", fmt.Errorf("taurinrt: %w", err)
			}
		}
	}
	return dst, nil
}

// copyTree copies every regular file under src into dst preserving the
// relative layout (used for the CEF distribution: top-level resources plus
// subdirectories like locales/).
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

// NeedsDav1d reports whether the bundle expects libdav1d.so.7. Only the
// Linux wry runtime links the AVIF transcoder; cef decodes AVIF in Chromium.
func NeedsDav1d(platform, engine string) bool {
	return platform != "windows" && engine != EngineCef
}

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
