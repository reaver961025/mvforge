// Package packager assembles the portable release: a directory holding the
// taurin runtime, the processed game (www/), platform launchers and docs,
// compressed into a 7z archive at the requested compression level using the
// vendored 7zz binary.
package packager

import (
        "fmt"
        "io/fs"
        "os"
        "os/exec"
        "path/filepath"
        "runtime"
        "strings"

        "github.com/reaver961025/mvforge/pkg/relfilter"
        "github.com/reaver961025/mvforge/pkg/taurinrt"
)

// Options for the portable bundle.
type Options struct {
        // Platform: "linux" or "windows".
        Platform string
        // Engine is the runtime flavor ("wry"|"cef"); it decides the installed
        // executable name and the launcher arguments.
        Engine string
        // GameTitle is used for directory/launcher naming.
        GameTitle string
        // CompressionLevel 0..9 (9 = maximum).
        CompressionLevel int
        // RuntimeExe is the path of the runtime executable to place next to www/.
        RuntimeExe string
        // RuntimeLibDir (optional) holds libdav1d.so.7 etc. for Linux (wry).
        RuntimeLibDir string
        // RuntimeExtras (optional) are files copied alongside the runtime
        // executable (e.g. WebView2Loader.dll for Windows wry).
        RuntimeExtras []string
        // RuntimeCefDir (optional) is the CEF distribution (libcef, icudtl.dat,
        // *.pak, locales/…) installed next to the runtime when the release uses
        // the cef engine (official CEF distribution; no compile step).
        RuntimeCefDir string
        // Readme/License text files (optional, copied verbatim).
        ReadmeFile  string
        LicenseFile string
}

// Result of a packaging run.
type Result struct {
        Dir     string // staged release directory
        Archive string // .7z path
        Bytes   int64
        Files   int
}

// Find7zz locates the vendored 7zz binary (third_party/7zz/7zz or 7zz.exe).
func Find7zz() (string, error) {
        name := "7zz"
        if runtime.GOOS == "windows" {
                name = "7zz.exe"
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
                p := filepath.Join(r, "7zz", name)
                if st, err := os.Stat(p); err == nil && st.Mode().IsRegular() {
                        // absoluta: los comandos corren con cmd.Dir distinto al del
                        // proceso, y una ruta relativa no resolvería desde allí
                        if abs, err := filepath.Abs(p); err == nil {
                                return abs, nil
                        }
                        return p, nil
                }
        }
        // system fallback
        if p, err := exec.LookPath("7zz"); err == nil {
                return p, nil
        }
        if p, err := exec.LookPath("7z"); err == nil {
                return p, nil
        }
        return "", fmt.Errorf("packager: 7zz no encontrado (third_party/7zz)")
}

// SanitizeTitle makes a filesystem-safe name from the game title.
func SanitizeTitle(title string) string {
        repl := strings.NewReplacer(
                " ", "_", "/", "_", "\\", "_", ":", "_", "*", "_", "?", "_",
                `"`, "_", "<", "_", ">", "_", "|", "_", "\n", "", "\r", "",
        )
        out := repl.Replace(strings.TrimSpace(title))
        out = strings.Trim(out, "_")
        if out == "" {
                out = "Game"
        }
        return out
}

// Stage copies gameRoot into releaseDir/<name>/www, adds the runtime,
// launchers and docs. The source project is never modified.
func Stage(releaseDir string, gameRoot string, o Options) (string, error) {
        name := SanitizeTitle(o.GameTitle)
        gameDir := filepath.Join(releaseDir, name)
        www := filepath.Join(gameDir, "www")
        if err := copyTree(gameRoot, www); err != nil {
                return "", fmt.Errorf("packager: copiando www: %w", err)
        }

        // runtime executable
        rtName := taurinrt.ExeNameFor(o.Platform, engineOf(o))
        dst := filepath.Join(gameDir, rtName)
        if err := copyFile(o.RuntimeExe, dst, 0o755); err != nil {
                return "", fmt.Errorf("packager: runtime: %w", err)
        }
        // launchers con los argumentos del engine (cef añade --url etc.)
        if o.Platform == "linux" {
                sh := filepath.Join(gameDir, "start.sh")
                if err := os.WriteFile(sh, []byte(launcherScriptLinux(o, rtName)), 0o755); err != nil {
                        return "", err
                }
        } else {
                bat := filepath.Join(gameDir, "start.bat")
                if err := os.WriteFile(bat, []byte(launcherScriptWindows(o, rtName)), 0o644); err != nil {
                        return "", err
                }
        }
        // runtime libs (libdav1d.so.7 …) — FLAT junto al ejecutable (v0.13.0):
        // el binario taurin se compila con rpath $ORIGIN (sin /lib), así que las
        // libs viven al mismo nivel que el exe. cef no las necesita (RPATH
        // $ORIGIN por defecto, decodifica AVIF dentro de Chromium).
        if taurinrt.NeedsDav1d(o.Platform, engineOf(o)) && o.RuntimeLibDir != "" {
                entries, err := os.ReadDir(o.RuntimeLibDir)
                if err != nil {
                        return "", fmt.Errorf("packager: lib: %w", err)
                }
                for _, e := range entries {
                        if e.IsDir() {
                                continue
                        }
                        if err := copyFile(filepath.Join(o.RuntimeLibDir, e.Name()),
                                filepath.Join(gameDir, e.Name()), 0o644); err != nil {
                                return "", fmt.Errorf("packager: lib %s: %w", e.Name(), err)
                        }
                }
        }
        // distribución CEF junto al runtime (engine cef): fusionar el layout
        // oficial (Release/ + Resources/) en plano junto al lanzador —
        // cefsimple/cefclient cargan libcef, icudtl.dat y *.pak del directorio
        // del ejecutable, no de subdirectorios.
        if o.RuntimeCefDir != "" {
                for _, src := range taurinrt.CefSourceDirs(o.RuntimeCefDir) {
                        if err := copyTree(src, gameDir); err != nil {
                                return "", fmt.Errorf("packager: bundle CEF (%s): %w", src, err)
                        }
                }
        }
        // archivos extra junto al runtime (WebView2Loader.dll …)
        for _, extra := range o.RuntimeExtras {
                if err := copyFile(extra, filepath.Join(gameDir, filepath.Base(extra)), 0o644); err != nil {
                        return "", fmt.Errorf("packager: runtime extra: %w", err)
                }
        }

        // docs
        if o.ReadmeFile != "" {
                copyFile(o.ReadmeFile, filepath.Join(gameDir, "README.txt"), 0o644)
        }
        if o.LicenseFile != "" {
                copyFile(o.LicenseFile, filepath.Join(gameDir, "LICENSE-taurin.txt"), 0o644)
        }
        return gameDir, nil
}

// cacheDirName es la caché interna de conversiones de mvforge: nunca se
// empaqueta en los releases (peso muerto para el usuario final).
const cacheDirName = ".mvforge-cache"

// Compress7z packs the staged directory into <name>.7z using the vendored
// 7zz with the given compression level (0..9).
func Compress7z(gameDir string, level int) (string, error) {
        exe, err := Find7zz()
        if err != nil {
                return "", err
        }
        if level < 0 || level > 9 {
                level = 9
        }
        parent := filepath.Dir(gameDir)
        name := filepath.Base(gameDir)
        out := filepath.Join(parent, name+".7z")
        // absoluta: el comando corre con cmd.Dir=parent y una ruta relativa no
        // resolvería desde allí (mismo fix que CompressZip)
        if abs, err := filepath.Abs(out); err == nil {
                out = abs
        }
        os.Remove(out)

        args := []string{"a", "-t7z",
                "-mx=" + fmt.Sprint(level),
                "-m0=lzma2",
                "-mfb=273",
                "-ms=on",
                // cinturón y tirantes: aunque el staging ya excluye la caché
                // (copyTree), el 7z no la debe incluir si el juego la trae.
                "-xr!" + cacheDirName,
                "--",
                out, name,
        }
        cmd := exec.Command(exe, args...)
        cmd.Dir = parent
        out8, err := cmd.CombinedOutput()
        if err != nil {
                return "", fmt.Errorf("packager: 7z: %w: %s", err, tailN(string(out8), 5))
        }
        if _, err := os.Stat(out); err != nil {
                return "", err
        }
        return out, nil
}

// CompressZip packs the CONTENTS of webRoot into a .zip at outPath, so that
// index.html sits at the archive root — the layout web hosts (itch.io,
// GitHub Pages, serveurs estáticos) expect for HTML5 games. Uses the vendored
// 7zz (-tzip) at the requested compression level (0..9).
func CompressZip(webRoot, outPath string, level int) (string, error) {
        exe, err := Find7zz()
        if err != nil {
                return "", err
        }
        if level < 0 || level > 9 {
                level = 9
        }
        if st, err := os.Stat(filepath.Join(webRoot, "index.html")); err != nil || st.IsDir() {
                return "", fmt.Errorf("packager: zip: %s no es una raíz web (falta index.html)", webRoot)
        }
        os.Remove(outPath)
        // "." como entrada + cwd=webRoot ⇒ archivos en la raíz del zip. La
        // salida se pasa absoluta: el cwd del comando es webRoot, así que una
        // outPath relativa se crearía dentro del staging en vez de donde el
        // pipeline la espera.
        absOut, err := filepath.Abs(outPath)
        if err != nil {
                return "", err
        }
        args := []string{"a", "-tzip", "-mx=" + fmt.Sprint(level),
                "-xr!" + cacheDirName, // sin caché de conversiones en el zip web
                "--", absOut, "."}
        cmd := exec.Command(exe, args...)
        cmd.Dir = webRoot
        out8, err := cmd.CombinedOutput()
        if err != nil {
                return "", fmt.Errorf("packager: zip: %w: %s", err, tailN(string(out8), 5))
        }
        if _, err := os.Stat(absOut); err != nil {
                return "", err
        }
        return outPath, nil
}

// WebRootCheck validates that a game root is ready for HTML5 web hosting.
// It returns human-readable warnings (empty when clean). It is advisory:
// the zip is produced regardless so the pipeline never blocks.
func WebRootCheck(webRoot string) []string {
        var warn []string
        b, err := os.ReadFile(filepath.Join(webRoot, "index.html"))
        if err != nil {
                warn = append(warn, "index.html no existe en la raíz web")
                return warn
        }
        html := string(b)
        // rutas absolutas se rompen si el juego se sirve en un subdirectorio
        for _, pat := range []string{`src="/`, `href="/`, `url('/`, `url("/`} {
                if strings.Contains(html, pat) {
                        warn = append(warn, "index.html usa rutas absolutas ("+pat+") — no resuelven en subdirectorios")
                        break
                }
        }
        // http:// en una página servida por HTTPS bloquea (mixed content)
        if strings.Contains(html, "http://") {
                warn = append(warn, "index.html contiene URLs http:// — el navegador las bloquea bajo HTTPS (mixed content)")
        }
        return warn
}

// Compress counts files/bytes of the staged release for reporting.
func Compress(gameDir string) (int, int64) {
        var n int
        var size int64
        _ = filepath.WalkDir(gameDir, func(_ string, d fs.DirEntry, err error) error {
                if err == nil && d.Type().IsRegular() {
                        n++
                        if i, err := d.Info(); err == nil {
                                size += i.Size()
                        }
                }
                return nil
        })
        return n, size
}

func copyTree(src, dst string) error {
        return filepath.WalkDir(src, func(p string, d fs.DirEntry, err error) error {
                if err != nil {
                        return err
                }
                rel, err := filepath.Rel(src, p)
                if err != nil {
                        return err
                }
                // v0.14.3: defensa en profundidad — el staging ya entra
                // filtrado (pipeline.copyTree), pero nada que no pertenezca
                // al juego (caché de conversiones, markdown, manifests de
                // Node, dotfiles, basura del SO) debe poder llegar al
                // release ni siquiera si otro paso lo siembra en staging.
                if rel != "." {
                        if d.IsDir() && relfilter.IsJunkDir(d.Name()) {
                                return filepath.SkipDir
                        }
                        if !d.IsDir() && relfilter.IsJunkFile(d.Name()) {
                                return nil
                        }
                }
                target := filepath.Join(dst, rel)
                if d.IsDir() {
                        return os.MkdirAll(target, 0o755)
                }
                if d.Type().IsRegular() {
                        info, err := d.Info()
                        if err != nil {
                                return err
                        }
                        perm := info.Mode().Perm()
                        if rel == "taurin" || rel == "taurin.exe" || strings.HasSuffix(rel, ".sh") {
                                perm = 0o755
                        }
                        return copyFile(p, target, perm)
                }
                return nil // symlinks etc.: skip
        })
}

func copyFile(src, dst string, perm os.FileMode) error {
        if _, err := os.Stat(src); err != nil {
                return err
        }
        // staging→release comparte filesystem y los archivos ya no se
        // modifican: hardlink primero (ahorra espacio y tiempo). Los symlinks
        // se copian de verdad para no embutir rutas ajenas en el release.
        if st, err := os.Lstat(src); err == nil && st.Mode()&os.ModeSymlink == 0 {
                if os.MkdirAll(filepath.Dir(dst), 0o755) == nil {
                        if err := os.Link(src, dst); err == nil {
                                return nil
                        }
                        // EXDEV u otro fallo → copia real abajo
                }
        }
        in, err := os.Open(src)
        if err != nil {
                return err
        }
        defer in.Close()
        if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
                return err
        }
        out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, perm)
        if err != nil {
                return err
        }
        if _, err := out.ReadFrom(in); err != nil { //nolint
                out.Close()
                return err
        }
        return out.Close()
}

func tailN(s string, n int) string {
        lines := strings.Split(strings.TrimSpace(s), "\n")
        if len(lines) > n {
                lines = lines[len(lines)-n:]
        }
        return strings.Join(lines, " | ")
}

// engineOf returns the normalized engine of the options (empty → wry).
func engineOf(o Options) string {
        if o.Engine == taurinrt.EngineCef {
                return taurinrt.EngineCef
        }
        return taurinrt.EngineWry
}

// launcherScriptLinux renders start.sh for the release.
func launcherScriptLinux(o Options, exeFile string) string {
        rt := taurinrt.Runtime{Platform: "linux", Engine: engineOf(o)}
        return rt.LauncherScript(exeFile)
}

// launcherScriptWindows renders start.bat for the release.
func launcherScriptWindows(o Options, exeFile string) string {
        rt := taurinrt.Runtime{Platform: "windows", Engine: engineOf(o)}
        return rt.LauncherScript(exeFile)
}
