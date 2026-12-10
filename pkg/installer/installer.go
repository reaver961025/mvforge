// Package installer generates installers for processed RPG Maker MV games:
//
//   - Windows: self-extracting 7z installer (7zS2.sfx built from the official
//     LZMA SDK) that copies the game to %LOCALAPPDATA%\Programs, creates a
//     desktop shortcut, and registers an uninstall entry.
//   - Linux .deb: pure-Go ar+tar+gzip packaging with a .desktop integration.
//   - Linux AppImage: type-2 runtime + mksquashfs (both vendored), squashfs
//     gives the highest compression for the on-disk footprint.
//   - Linux install.sh: sudo-friendly self-install script.
package installer

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

// Meta describes the game being installed.
type Meta struct {
	Name        string // sanitized, e.g. Mini_Quest
	Title       string // display title, e.g. Mini Quest
	Version     string
	ExeName     string // launcher name inside the payload ("taurin"/"taurin.exe" or renamed)
	Description string
	// LaunchArgs son los flags del runtime (p. ej. los del engine cef con
	// --url="file://$PWD/www/index.html"); vacío = sin flags (engine wry).
	// Los usan AppRun del AppImage y el launcher del .deb para que la URL
	// resuelva desde el directorio del juego (ambos hacen cd antes del
	// exec, así que $PWD es el directorio del juego).
	LaunchArgs string
}

// ---------- Windows SFX ----------

// SFXModule locates the vendored 7zS2.sfx.
func SFXModule() (string, error) {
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
		p := filepath.Join(r, "sfx", "7zS2.sfx")
		if st, err := os.Stat(p); err == nil && st.Mode().IsRegular() {
			return p, nil
		}
	}
	return "", fmt.Errorf("installer: 7zS2.sfx no encontrado (third_party/sfx)")
}

// BuildWindowsSFX creates <out>.exe: 7zS2.sfx + config + payload 7z built
// from gameDir (the staged portable release directory).
func BuildWindowsSFX(gameDir string, m Meta, out string, sevenZip string, level int) (string, error) {
	sfx, err := SFXModule()
	if err != nil {
		return "", err
	}
	if level < 0 || level > 9 {
		level = 9
	}

	// payload.7z: everything in gameDir + setup.cmd + uninstall.cmd
	tmp, err := os.MkdirTemp("", "mvforge-sfx-*")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(tmp)

	payloadDir := filepath.Join(tmp, "payload")
	if err := copyTree(gameDir, payloadDir); err != nil {
		return "", err
	}
	setup := renderWindowsSetup(m)
	if err := os.WriteFile(filepath.Join(payloadDir, "setup.cmd"), []byte(setup), 0o644); err != nil {
		return "", err
	}
	un := renderWindowsUninstall(m)
	if err := os.WriteFile(filepath.Join(payloadDir, "uninstall.cmd"), []byte(un), 0o644); err != nil {
		return "", err
	}

	payload7z := filepath.Join(tmp, "payload.7z")
	cmd := exec.Command(sevenZip, "a", "-t7z",
		"-mx="+fmt.Sprint(level), "-m0=lzma2", "-mfb=273", "-ms=on", "--", payload7z, ".")
	cmd.Dir = payloadDir
	if out8, err := cmd.CombinedOutput(); err != nil {
		return "", fmt.Errorf("installer: payload 7z: %w: %s", err, tail(string(out8)))
	}

	// config.txt for the 7zS2 module
	cfg := ";!@Install@!UTF-8!\r\n" +
		"Title=\"" + m.Title + " — Instalación\"\r\n" +
		"BeginPrompt=\"¿Instalar " + m.Title + "?\"\r\n" +
		"RunProgram=\"setup.cmd\"\r\n" +
		";!@InstallEnd!\r\n"

	outFile, err := os.Create(out)
	if err != nil {
		return "", err
	}
	defer outFile.Close()
	if err := appendFile(outFile, sfx); err != nil {
		return "", fmt.Errorf("installer: sfx: %w", err)
	}
	if _, err := fmt.Fprint(outFile, cfg); err != nil {
		return "", fmt.Errorf("installer: config sfx: %w", err)
	}
	if err := appendFile(outFile, payload7z); err != nil {
		return "", fmt.Errorf("installer: payload sfx: %w", err)
	}
	if err := os.Chmod(out, 0o755); err != nil {
		return "", err
	}
	return out, nil
}

func renderWindowsSetup(m Meta) string {
	name := m.Name
	// título apto para PowerShell de una comilla simple: '' = '
	title := strings.ReplaceAll(m.Title, "'", "''")
	// engine cef: cefsimple sin --url abre su página por defecto (no el
	// juego). Los accesos directos llevan los flags con la URL absoluta
	// del directorio instalado (DSTURL = DST con barras /, requisito de
	// una file:// válida — file://host/ruta significa "host").
	argsLine := ""
	if m.LaunchArgs != "" {
		argsLine = " $lnk.Arguments = '--no-sandbox --allow-universal-access-from-files --url=\"file:///%DSTURL%/www/index.html\"';"
	}
	urlSet := ""
	if m.LaunchArgs != "" {
		urlSet = "set \"DSTURL=%DST:\\=/%\"\n"
	}
	return `@echo off
setlocal EnableExtensions
set "SRC=%~dp0"
set "DST=%LOCALAPPDATA%\Programs\` + name + `"
` + urlSet + `set "TITLE=` + m.Title + `"

echo Instalando %TITLE% ...
if not exist "%DST%" mkdir "%DST%"
robocopy "%SRC%" "%DST%" /E /XF setup.cmd uninstall.cmd /NFL /NDL /NJH /NJS >nul
if errorlevel 8 goto :err

rem --- acceso directo en el escritorio ---
powershell -NoProfile -ExecutionPolicy Bypass -Command ^
 "$ws = New-Object -ComObject WScript.Shell; $lnk = $ws.CreateShortcut([IO.Path]::Combine($ws.SpecialFolders['Desktop'], '` + title + `.lnk')); $lnk.TargetPath = '%DST%\` + m.ExeName + `'; $lnk.WorkingDirectory = '%DST%';` + argsLine + ` $lnk.Save()"

rem --- acceso directo en el menu inicio ---
powershell -NoProfile -ExecutionPolicy Bypass -Command ^
 "$ws = New-Object -ComObject WScript.Shell; $dir = [IO.Path]::Combine($ws.SpecialFolders['Programs'], '` + title + `'); New-Item -ItemType Directory -Force -Path $dir | Out-Null; $lnk = $ws.CreateShortcut([IO.Path]::Combine($dir, '` + title + `.lnk')); $lnk.TargetPath = '%DST%\` + m.ExeName + `'; $lnk.WorkingDirectory = '%DST%';` + argsLine + ` $lnk.Save()"

rem --- registro para desinstalar ---
set "SW=HKCU\Software\Microsoft\Windows\CurrentVersion\Uninstall\` + name + `"
reg add "%SW%" /v DisplayName   /t REG_SZ /d "` + m.Title + `" /f >nul
reg add "%SW%" /v DisplayVersion /t REG_SZ /d "` + m.Version + `" /f >nul
reg add "%SW%" /v InstallLocation /t REG_SZ /d "%DST%" /f >nul
reg add "%SW%" /v UninstallString /t REG_SZ /d "\"%DST%\uninstall.cmd\"" /f >nul
reg add "%SW%" /v Publisher /t REG_SZ /d "mvforge" /f >nul
reg add "%SW%" /v NoModify /t REG_DWORD /d 1 /f >nul
reg add "%SW%" /v NoRepair /t REG_DWORD /d 1 /f >nul

echo Instalado en: %DST%
echo Accesos directos creados en el escritorio y el menu Inicio.
(ping -n 3 127.0.0.1 >nul) & exit /b 0
:err
echo ERROR: no se pudo copiar el juego (robocopy %errorlevel%).
pause
exit /b 1
`
}

func renderWindowsUninstall(m Meta) string {
	// título apto para PowerShell de una comilla simple: '' = '
	title := strings.ReplaceAll(m.Title, "'", "''")
	return `@echo off
setlocal
set "DST=%LOCALAPPDATA%\Programs\` + m.Name + `"
set "TITLE=` + m.Title + `"

echo Desinstalando %TITLE% ...
reg delete "HKCU\Software\Microsoft\Windows\CurrentVersion\Uninstall\` + m.Name + `" /f >nul 2>&1
powershell -NoProfile -ExecutionPolicy Bypass -Command ^
 "Remove-Item -Force ([IO.Path]::Combine((New-Object -ComObject WScript.Shell).SpecialFolders['Desktop'], '` + title + `.lnk')) -ErrorAction SilentlyContinue; Remove-Item -Recurse -Force ([IO.Path]::Combine((New-Object -ComObject WScript.Shell).SpecialFolders['Programs'], '` + title + `')) -ErrorAction SilentlyContinue"
rd /s /q "%DST%"
echo Listo.
pause
`
}

// ---------- .deb (pure Go) ----------

// BuildDeb writes a .deb package at out that installs the game under
// /opt/<name> with a /usr/bin launcher and .desktop entry.
func BuildDeb(gameDir string, m Meta, out string) (string, error) {
	dataTar, err := buildDebData(gameDir, m)
	if err != nil {
		return "", err
	}
	controlTar, err := buildDebControl(m)
	if err != nil {
		return "", err
	}

	f, err := os.Create(out)
	if err != nil {
		return "", err
	}
	defer f.Close()
	if _, err := io.WriteString(f, "!<arch>\n"); err != nil {
		return "", err
	}
	w := newArWriter(f)
	if err := w.write("debian-binary", []byte("2.0\n"), 0o100644); err != nil {
		return "", err
	}
	if err := w.write("control.tar.gz", controlTar, 0o100644); err != nil {
		return "", err
	}
	if err := w.write("data.tar.gz", dataTar, 0o100644); err != nil {
		return "", err
	}
	return out, nil
}

func buildDebData(gameDir string, m Meta) ([]byte, error) {
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)

	now := time.Now().UTC()

	// /opt/<name>/ tree
	err := filepath.WalkDir(gameDir, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(gameDir, p)
		rel = filepath.ToSlash(rel)
		target := "./opt/" + m.Name + "/" + rel
		info, err2 := d.Info()
		if err2 != nil {
			return err2
		}
		if d.IsDir() {
			return tw.WriteHeader(&tar.Header{
				Name: target, Mode: 0o755, ModTime: now, Typeflag: tar.TypeDir,
			})
		}
		if !d.Type().IsRegular() {
			return nil
		}
		hdr := &tar.Header{
			Name: target, Size: info.Size(),
			Mode:    int64(info.Mode().Perm()),
			ModTime: now, Typeflag: tar.TypeReg,
		}
		if strings.HasSuffix(rel, "taurin") || strings.HasSuffix(rel, ".sh") {
			hdr.Mode = 0o755
		}
		if err := tw.WriteHeader(hdr); err != nil {
			return err
		}
		src, err := os.Open(p)
		if err != nil {
			return err
		}
		defer src.Close()
		_, err = io.Copy(tw, src)
		return err
	})
	if err != nil {
		return nil, err
	}

	// /usr/bin/<name> launcher
	launcher := "#!/bin/sh\ncd /opt/" + m.Name + "/" + m.Name + "\nexec ./" + m.ExeName
	if m.LaunchArgs != "" {
		launcher += " " + m.LaunchArgs
	}
	launcher += " \"$@\"\n"
	if err := writeTarFile(tw, "./usr/bin/"+m.Name, []byte(launcher), 0o755, now); err != nil {
		return nil, err
	}
	// .desktop
	desktop := "[Desktop Entry]\n" +
		"Type=Application\n" +
		"Name=" + m.Title + "\n" +
		"Exec=" + m.Name + "\n" +
		"Path=/opt/" + m.Name + "/" + m.Name + "\n" +
		"Icon=" + m.Name + "\n" +
		"Terminal=false\n" +
		"Categories=Game;\n" +
		"Comment=" + m.Description + "\n"
	if err := writeTarFile(tw, "./usr/share/applications/"+m.Name+".desktop", []byte(desktop), 0o644, now); err != nil {
		return nil, err
	}

	if err := tw.Close(); err != nil {
		return nil, err
	}
	if err := gz.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func buildDebControl(m Meta) ([]byte, error) {
	control := "Package: " + strings.ToLower(m.Name) + "\n" +
		"Version: " + m.Version + "\n" +
		"Section: games\n" +
		"Priority: optional\n" +
		"Architecture: amd64\n" +
		"Depends: libwebkit2gtk-4.1-0, libasound2\n" +
		"Maintainer: mvforge <mvforge@localhost>\n" +
		"Description: " + m.Description + "\n" +
		" RPG Maker MV game packaged by mvforge (taurin runtime).\n"
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	now := time.Now().UTC()
	if err := writeTarFile(tw, "./control", []byte(control), 0o644, now); err != nil {
		return nil, err
	}
	// postinst: refresh desktop database
	post := "#!/bin/sh\nset -e\nupdate-desktop-database /usr/share/applications 2>/dev/null || true\n"
	if err := writeTarFile(tw, "./postinst", []byte(post), 0o755, now); err != nil {
		return nil, err
	}
	if err := tw.Close(); err != nil {
		return nil, err
	}
	if err := gz.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func writeTarFile(tw *tar.Writer, name string, data []byte, mode int64, mod time.Time) error {
	if err := tw.WriteHeader(&tar.Header{
		Name: name, Size: int64(len(data)), Mode: mode, ModTime: mod, Typeflag: tar.TypeReg,
	}); err != nil {
		return err
	}
	_, err := tw.Write(data)
	return err
}

// arWriter implements the minimal `ar` archive format used by .deb.
type arWriter struct {
	w io.Writer
}

func newArWriter(w io.Writer) *arWriter { return &arWriter{w: w} }

func (a *arWriter) write(name string, data []byte, mode uint32) error {
	hdr := fmt.Sprintf("%-16s%-12d%-6d%-6d%-8o%-10d`\n",
		name+"/", 0, 0, 0, mode, len(data))
	if _, err := io.WriteString(a.w, hdr); err != nil {
		return err
	}
	if _, err := a.w.Write(data); err != nil {
		return err
	}
	if len(data)%2 == 1 {
		_, err := a.w.Write([]byte("\n")) // padding
		return err
	}
	return nil
}

// ---------- helpers ----------

func appendFile(dst io.Writer, path string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	_, err = io.Copy(dst, f)
	return err
}

func copyTree(src, dst string) error {
	return filepath.WalkDir(src, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, p)
		if err != nil {
			return err
		}
		target := filepath.Join(dst, rel)
		if d.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		if !d.Type().IsRegular() {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		perm := info.Mode().Perm()
		base := filepath.Base(p)
		if base == "taurin" || base == "taurin.exe" || strings.HasSuffix(base, ".sh") {
			perm = 0o755
		}
		in, err := os.Open(p)
		if err != nil {
			return err
		}
		defer in.Close()
		os.MkdirAll(filepath.Dir(target), 0o755)
		out, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, perm)
		if err != nil {
			return err
		}
		if _, err := io.Copy(out, in); err != nil {
			out.Close()
			return err
		}
		return out.Close()
	})
}

func tail(s string) string {
	lines := strings.Split(strings.TrimSpace(s), "\n")
	if len(lines) > 3 {
		lines = lines[len(lines)-3:]
	}
	return strings.Join(lines, " | ")
}

// PlatformIsWindows is a tiny helper for callers.
func PlatformIsWindows() bool { return runtime.GOOS == "windows" }
