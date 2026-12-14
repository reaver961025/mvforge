package packager_test

import (
	"archive/zip"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/reaver961025/mvforge/internal/fixture"
	"github.com/reaver961025/mvforge/pkg/packager"
)

// TestCompressZipRelativeOut reproduce el bug del zip con -out relativo: el
// comando corre con cwd=webRoot, así que la salida debe resolverse absoluta;
// el zip tiene que aparecer donde el pipeline (y el usuario) lo espera y no
// dentro del staging del juego.
func TestCompressZipRelativeOut(t *testing.T) {
	setThirdParty(t)
	m := fixture.New(t.TempDir())
	// cwd del test = directorio aleatorio; out relativo a ese cwd
	cwd := t.TempDir()
	out := "rel-out/My_Game-web.zip"
	t.Chdir(cwd)
	defer t.Chdir("/") // restaurar aunque el test falle

	if _, err := packager.CompressZip(m.Root, out, 5); err != nil {
		t.Fatalf("CompressZip: %v", err)
	}
	// el zip vive bajo cwd/rel-out, no dentro del proyecto ni del staging
	if _, err := os.Stat(filepath.Join(cwd, out)); err != nil {
		t.Fatalf("el zip no está en %s: %v", filepath.Join(cwd, out), err)
	}
	if _, err := os.Stat(filepath.Join(m.Root, out)); err == nil {
		t.Fatalf("el zip se creó DENTRO del proyecto (%s): bug", filepath.Join(m.Root, out))
	}
	zr, err := zip.OpenReader(filepath.Join(cwd, out))
	if err != nil {
		t.Fatal(err)
	}
	defer zr.Close()
	for _, f := range zr.File {
		if strings.HasPrefix(f.Name, "game/") || strings.HasSuffix(f.Name, "/game/index.html") {
			t.Errorf("el zip no debe contener el prefijo del staging: %s", f.Name)
		}
	}
}

// TestStageLaunchersCef verifica que el release cef instala taurin-cef y
// lanzadores con los switches CEF (--url, --no-sandbox…).
func TestStageLaunchersCef(t *testing.T) {
	tmp := t.TempDir()
	binDir := filepath.Join(tmp, "taurin-bin", "linux")
	os.MkdirAll(binDir, 0o755)
	os.WriteFile(filepath.Join(binDir, "taurin-cef"), []byte("#!/bin/sh\n"), 0o755)
	t.Setenv("MVFORGE_THIRD_PARTY", tmp)

	m := fixture.New(t.TempDir())
	gameDir, err := packager.Stage(filepath.Join(t.TempDir(), "rel"), m.Root, packager.Options{
		Platform:   "linux",
		Engine:     "cef",
		GameTitle:  "Mi Juego",
		RuntimeExe: filepath.Join(binDir, "taurin-cef"),
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(gameDir, "taurin-cef")); err != nil {
		t.Fatalf("release sin taurin-cef: %v", err)
	}
	if _, err := os.Stat(filepath.Join(gameDir, "www", "index.html")); err != nil {
		t.Fatalf("release sin www: %v", err)
	}
	sh, err := os.ReadFile(filepath.Join(gameDir, "start.sh"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"--no-sandbox", "--allow-universal-access-from-files", `--url="file://$PWD/www/index.html"`} {
		if !strings.Contains(string(sh), want) {
			t.Errorf("start.sh sin %q: %s", want, sh)
		}
	}
	// la URL rota del reporte ERR_INVALID_URL no debe volver a emitirse:
	// file://www/… significa "host www", no una ruta
	if strings.Contains(string(sh), "file://www/") {
		t.Errorf("start.sh con la URL rota file://www/: %s", sh)
	}

	// wry: el mismo Stage con engine wry no lleva switches
	gameDir2, err := packager.Stage(filepath.Join(t.TempDir(), "rel2"), m.Root, packager.Options{
		Platform:   "linux",
		Engine:     "wry",
		GameTitle:  "Mi Juego",
		RuntimeExe: filepath.Join(binDir, "taurin"),
	})
	if err == nil {
		if _, err := os.Stat(filepath.Join(gameDir2, "taurin")); err != nil {
			t.Errorf("release wry sin taurin: %v", err)
		}
	}

	// windows/cef: start.bat con la URL absoluta a partir de %~dp0
	// normalizada (barras /), no la forma rota
	winBin := filepath.Join(tmp, "taurin-bin", "windows")
	os.MkdirAll(winBin, 0o755)
	os.WriteFile(filepath.Join(winBin, "taurin-cef.exe"), []byte("MZ"), 0o755)
	gameDir3, err := packager.Stage(filepath.Join(t.TempDir(), "rel3"), m.Root, packager.Options{
		Platform:   "windows",
		Engine:     "cef",
		GameTitle:  "Mi Juego",
		RuntimeExe: filepath.Join(winBin, "taurin-cef.exe"),
	})
	if err != nil {
		t.Fatal(err)
	}
	bat, err := os.ReadFile(filepath.Join(gameDir3, "start.bat"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"--no-sandbox", "--allow-universal-access-from-files", `set "GAMEDIR=%~dp0"`, `--url="file:///%GAMEDIR:\=/%www/index.html"`} {
		if !strings.Contains(string(bat), want) {
			t.Errorf("start.bat sin %q: %s", want, bat)
		}
	}
	if strings.Contains(string(bat), "file://www/") {
		t.Errorf("start.bat con la URL rota file://www/: %s", bat)
	}
}
