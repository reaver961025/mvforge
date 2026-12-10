// Package installer: AppImage (type 2 runtime + squashfs) y install.sh.
package installer

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// ---------- AppImage ----------

// AppImageRT locates the vendored type-2 runtime.
func AppImageRT() (string, error) {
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
		p := filepath.Join(r, "appimage", "runtime-x86_64")
		if st, err := os.Stat(p); err == nil && st.Mode().IsRegular() {
			return p, nil
		}
	}
	return "", fmt.Errorf("installer: runtime AppImage no encontrado (third_party/appimage)")
}

// FindMksquashfs locates the vendored mksquashfs (with bundled libs).
func FindMksquashfs() (string, error) {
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
		dir := filepath.Join(r, "squashfs", "linux-amd64")
		p := filepath.Join(dir, "mksquashfs")
		if st, err := os.Stat(p); err == nil && st.Mode().IsRegular() {
			// absoluta: mksquashfs se ejecuta con cmd.Dir propio y una
			// ruta relativa no resolvería desde allí
			if abs, err := filepath.Abs(p); err == nil {
				return abs, nil
			}
			return p, nil
		}
	}
	if p, err := exec.LookPath("mksquashfs"); err == nil {
		return p, nil
	}
	return "", fmt.Errorf("installer: mksquashfs no encontrado")
}

// BuildAppImage creates an AppImage (squashfs de máxima compresión) from the
// staged release directory. out = target .AppImage path.
func BuildAppImage(gameDir string, m Meta, out string, compLevel string) (string, error) {
	rt, err := AppImageRT()
	if err != nil {
		return "", err
	}
	mksquashfs, err := FindMksquashfs()
	if err != nil {
		return "", err
	}

	tmp, err := os.MkdirTemp("", "mvforge-appimage-*")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(tmp)

	// AppDir
	appdir := filepath.Join(tmp, m.Name+".AppDir")
	if err := copyTree(gameDir, appdir); err != nil {
		return "", err
	}

	// icon: reuse the game's icon if present, else a generated placeholder
	icon := filepath.Join(appdir, "www", "icon", "icon.png")
	if _, err := os.Stat(icon); err != nil {
		// www/img/system? use any small png as fallback
		cands, _ := filepath.Glob(filepath.Join(appdir, "www", "img", "system", "*.png"))
		if len(cands) > 0 {
			icon = cands[0]
		}
	}
	if _, err := os.Stat(icon); err == nil {
		copyFileTo(icon, filepath.Join(appdir, m.Name+".png"))
	}

	// .desktop
	desktop := "[Desktop Entry]\n" +
		"Type=Application\n" +
		"Name=" + m.Title + "\n" +
		"Exec=" + m.ExeName + "\n" +
		"Icon=" + m.Name + "\n" +
		"Terminal=false\n" +
		"Categories=Game;\n"
	if err := os.WriteFile(filepath.Join(appdir, m.Name+".desktop"), []byte(desktop), 0o644); err != nil {
		return "", err
	}
	// AppRun
	apprun := "#!/bin/sh\nHERE=\"$(dirname \"$(readlink -f \"$0\")\")\"\ncd \"$HERE\"\nexec \"$HERE\"/" + m.ExeName + " " + m.LaunchArgs + " \"$@\"\n"
	if m.LaunchArgs == "" {
		apprun = "#!/bin/sh\nHERE=\"$(dirname \"$(readlink -f \"$0\")\")\"\ncd \"$HERE\"\nexec \"$HERE\"/" + m.ExeName + " \"$@\"\n"
	}
	if err := os.WriteFile(filepath.Join(appdir, "AppRun"), []byte(apprun), 0o755); err != nil {
		return "", err
	}

	// squashfs (compresión máxima: xz, block 1M)
	img := filepath.Join(tmp, "squashfs.img")
	args := []string{appdir, img,
		"-root-owned", "-noappend", "-no-progress", "-quiet",
		"-comp", compLevel, "-b", "1M", "-Xdict-size", "100%",
	}
	cmd := exec.Command(mksquashfs, args...)
	libDir := filepath.Join(filepath.Dir(mksquashfs), "lib")
	if st, err := os.Stat(libDir); err == nil && st.IsDir() {
		cmd.Env = append(os.Environ(), "LD_LIBRARY_PATH="+libDir)
	}
	if out8, err := cmd.CombinedOutput(); err != nil {
		return "", fmt.Errorf("installer: mksquashfs: %w: %s", err, tail(string(out8)))
	}

	// runtime + squashfs
	if err := copyFileTo(rt, out); err != nil {
		return "", err
	}
	f, err := os.OpenFile(out, os.O_APPEND|os.O_WRONLY, 0o755)
	if err != nil {
		return "", err
	}
	defer f.Close()
	src, err := os.Open(img)
	if err != nil {
		return "", err
	}
	defer src.Close()
	if _, err := f.ReadFrom(src); err != nil { //nolint
		return "", err
	}
	os.Chmod(out, 0o755)
	return out, nil
}

// ---------- install.sh (self-install Linux) ----------

// RenderInstallSh returns a self-contained installation script for the
// portable bundle (unzips next to itself; requires 7z or p7zip present).
func RenderInstallSh(m Meta) string {
	return `#!/bin/sh
# Instalador generado por mvforge para '` + m.Title + `'.
# Uso: sh install.sh [--prefix DIR]   (default: $HOME/.local)
set -e
PREFIX="$HOME/.local"
if [ "$1" = "--prefix" ] && [ -n "$2" ]; then PREFIX="$2"; shift 2; fi
HERE="$(cd "$(dirname "$0")" && pwd)"
DEST="$PREFIX/opt/` + m.Name + `"

echo "Instalando ` + m.Title + ` en $DEST ..."
mkdir -p "$DEST"
if command -v 7zz >/dev/null 2>&1; then SEVENZ=7zz
elif command -v 7z >/dev/null 2>&1; then SEVENZ=7z
elif command -v 7za >/dev/null 2>&1; then SEVENZ=7za
else echo "ERROR: necesitas 7-Zip (7zz/7z/7za) para descomprimir."; exit 1; fi
"$SEVENZ" x -y -o"$DEST" "$HERE/` + m.Name + `.7z" >/dev/null

# launcher en el PATH + entrada de escritorio
BIN="$PREFIX/bin"
mkdir -p "$BIN"
# el ejecutable se lanza via start.sh del release: es el que construye la
# URL file:// absoluta del juego (engine cef necesita --url=file://$PWD/...)
printf '#!/bin/sh\nexec "%s/` + m.Name + `/start.sh" "$@"\n' "$DEST" > "$BIN/` + m.Name + `"
chmod +x "$BIN/` + m.Name + `"

APPS="${XDG_DATA_HOME:-$HOME/.local/share}/applications"
mkdir -p "$APPS"
cat > "$APPS/` + m.Name + `.desktop" <<EOF2
[Desktop Entry]
Type=Application
Name=` + m.Title + `
Exec=` + m.Name + `
Path=$DEST/` + m.Name + `
Icon=` + m.Name + `
Terminal=false
Categories=Game;
EOF2
update-desktop-database "$APPS" 2>/dev/null || true
echo "Instalado. Ejecuta '` + m.Name + `' (o buscalo en el menu de aplicaciones)."
`
}

// InstallLocal performs the "install directly on this machine" mode for
// Linux: copies the staged release to ~/.local/opt/<name> (or prefix) and
// wires the launcher + .desktop.
func InstallLocal(gameDir string, m Meta, prefix string) (string, error) {
	if prefix == "" {
		if os.Getenv("HOME") != "" {
			prefix = filepath.Join(os.Getenv("HOME"), ".local")
		} else {
			prefix = "/usr/local"
		}
	}
	dest := filepath.Join(prefix, "opt", m.Name)
	if err := copyTree(gameDir, dest); err != nil {
		return "", err
	}
	bin := filepath.Join(prefix, "bin")
	if err := os.MkdirAll(bin, 0o755); err != nil {
		return "", err
	}
	// el ejecutable se lanza via start.sh del release: es el que construye
	// la URL file:// absoluta del juego (engine cef necesita --url)
	launcher := "#!/bin/sh\nexec \"" + filepath.Join(dest, "start.sh") + "\" \"$@\"\n"
	if err := os.WriteFile(filepath.Join(bin, m.Name), []byte(launcher), 0o755); err != nil {
		return "", err
	}
	apps := os.Getenv("XDG_DATA_HOME")
	if apps == "" {
		home := os.Getenv("HOME")
		apps = filepath.Join(home, ".local", "share")
	}
	apps = filepath.Join(apps, "applications")
	if err := os.MkdirAll(apps, 0o755); err != nil {
		return dest, nil // best effort
	}
	// Path=dest: el cwd del juego es la raíz del release (donde viven el
	// ejecutable y www/) — no dest/<Name>
	desktop := "[Desktop Entry]\nType=Application\nName=" + m.Title +
		"\nExec=" + m.Name + "\nPath=" + dest + "\nIcon=" + m.Name +
		"\nTerminal=false\nCategories=Game;\n"
	_ = os.WriteFile(filepath.Join(apps, m.Name+".desktop"), []byte(desktop), 0o644)
	_ = exec.Command("update-desktop-database", apps).Run()
	return dest, nil
}

func copyFileTo(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	defer out.Close()
	_, err = out.ReadFrom(in) //nolint
	return err
}

var _ = strings.TrimSpace
