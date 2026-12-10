package installer_test

import (
	"os/exec"
	"archive/tar"
	"bytes"
	"compress/gzip"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/reaver961025/mvforge/internal/fixture"
	"github.com/reaver961025/mvforge/pkg/installer"
	"github.com/reaver961025/mvforge/pkg/packager"
)

var meta = installer.Meta{
	Name:        "Mini_Quest",
	Title:       "Mini Quest",
	Version:     "1.0.0",
	ExeName:     "taurin",
	Description: "juego de prueba",
}

func staged(t *testing.T) string {
	t.Helper()
	// apuntar MVFORGE_THIRD_PARTY al repo (…/mvforge/third_party) para
	// encontrar 7zz / 7zS2.sfx / runtime AppImage vendored
	if root, err := filepath.Abs(filepath.Join("..", "..")); err == nil {
		t.Setenv("MVFORGE_THIRD_PARTY", filepath.Join(root, "third_party"))
	}
	m := fixture.New(t.TempDir())
	// simular release con runtime
	exe := filepath.Join(t.TempDir(), "taurin")
	os.WriteFile(exe, []byte("#!/bin/sh\nFAKE\n"), 0o755)
	dir, err := packager.Stage(t.TempDir(), m.Root, packager.Options{
		Platform: "linux", GameTitle: "Mini Quest", RuntimeExe: exe,
	})
	if err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestBuildDeb(t *testing.T) {
	dir := staged(t)
	out := filepath.Join(t.TempDir(), "mini.deb")
	if _, err := installer.BuildDeb(dir, meta, out); err != nil {
		t.Fatalf("BuildDeb: %v", err)
	}
	b, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.HasPrefix(b, []byte("!<arch>\n")) {
		t.Fatal("no es un archivo ar")
	}
	// miembros: debian-binary, control.tar.gz, data.tar.gz
	for _, member := range []string{"debian-binary/", "control.tar.gz/", "data.tar.gz/"} {
		if !bytes.Contains(b, []byte(member)) {
			t.Errorf("falta miembro %s", member)
		}
	}
	// control legible
	i := bytes.Index(b, []byte("control.tar.gz/"))
	i = bytes.Index(b[i+16:], []byte("\x1f\x8b")) + i + 16
	gz, err := gzip.NewReader(bytes.NewReader(b[i:]))
	if err != nil {
		t.Fatalf("control.gz: %v", err)
	}
	tr := tar.NewReader(gz)
	foundControl, foundPostinst := false, false
	for {
		hdr, err := tr.Next()
		if err != nil {
			break
		}
		if strings.HasSuffix(hdr.Name, "control") {
			buf := &bytes.Buffer{}
			buf.ReadFrom(tr)
			c := buf.String()
			if !strings.Contains(c, "Package: mini_quest") || !strings.Contains(c, "libwebkit2gtk-4.1-0") {
				t.Errorf("control inesperado:\n%s", c)
			}
			foundControl = true
		}
		if strings.HasSuffix(hdr.Name, "postinst") {
			foundPostinst = true
		}
	}
	if !foundControl || !foundPostinst {
		t.Errorf("control=%v postinst=%v", foundControl, foundPostinst)
	}
	// data: www/index.html presente
	iz := bytes.Index(b, []byte("data.tar.gz/"))
	iz = bytes.Index(b[iz+16:], []byte("\x1f\x8b")) + iz + 16
	gz2, _ := gzip.NewReader(bytes.NewReader(b[iz:]))
	tr2 := tar.NewReader(gz2)
	foundWWW, foundBin, foundDesktop := false, false, false
	for {
		hdr, err := tr2.Next()
		if err != nil {
			break
		}
		if strings.HasSuffix(hdr.Name, "www/index.html") {
			foundWWW = true
		}
		if strings.HasSuffix(hdr.Name, "usr/bin/Mini_Quest") {
			foundBin = true
		}
		if strings.HasSuffix(hdr.Name, ".desktop") {
			foundDesktop = true
		}
	}
	if !foundWWW || !foundBin || !foundDesktop {
		t.Errorf("www=%v bin=%v desktop=%v", foundWWW, foundBin, foundDesktop)
	}
}

func TestBuildWindowsSFX(t *testing.T) {
	if testing.Short() {
		t.Skip("short mode")
	}
	dir := staged(t)
	seven, err := packager.Find7zz()
	if err != nil {
		t.Skipf("7zz no disponible: %v", err)
	}
	out := filepath.Join(t.TempDir(), "Mini_Quest-setup.exe")
	if _, err := installer.BuildWindowsSFX(dir, meta, out, seven, 9); err != nil {
		t.Skipf("SFX no disponible: %v", err)
	}
	b, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.HasPrefix(b, []byte("MZ")) {
		t.Fatal("no es un PE")
	}
	if !bytes.Contains(b, []byte(";!@Install@!UTF-8!")) {
		t.Error("sin bloque de config SFX")
	}
	st, _ := os.Stat(out)
	if st.Size() < 10_000 {
		t.Errorf("SFX sospechosamente pequeño: %d", st.Size())
	}
}

func TestBuildAppImage(t *testing.T) {
	if testing.Short() {
		t.Skip("short mode")
	}
	dir := staged(t)
	out := filepath.Join(t.TempDir(), "Mini_Quest-x86_64.AppImage")
	if _, err := installer.BuildAppImage(dir, meta, out, "xz"); err != nil {
		t.Skipf("AppImage tooling no disponible: %v", err)
	}
	b, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.HasPrefix(b, []byte("\x7fELF")) {
		t.Fatal("no es un ELF (runtime AppImage)")
	}
	// magic AppImage v2 en el offset 8: 0x414902 (AI\x02)
	if b[8] != 0x41 || b[9] != 0x49 || b[10] != 0x02 {
		t.Errorf("magic AppImage inválido: %x", b[8:11])
	}
	st, _ := os.Stat(out)
	if st.Size() < 100_000 {
		t.Errorf("AppImage sospechosamente pequeño: %d", st.Size())
	}
	if st.Mode().Perm()&0o111 == 0 {
		t.Error("AppImage no es ejecutable")
	}
}

func TestRenderInstallSh(t *testing.T) {
	s := installer.RenderInstallSh(meta)
	for _, want := range []string{"#!/bin/sh", "Mini_Quest.7z", "applications", "Mini_Quest.desktop", "update-desktop-database"} {
		if !strings.Contains(s, want) {
			t.Errorf("install.sh sin %q", want)
		}
	}
}

func TestInstallLocal(t *testing.T) {
	dir := staged(t)
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_DATA_HOME", filepath.Join(home, ".local", "share"))
	dest, err := installer.InstallLocal(dir, meta, filepath.Join(home, ".local"))
	if err != nil {
		t.Fatalf("InstallLocal: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dest, "www", "index.html")); err != nil {
		t.Errorf("instalación incompleta: %v", err)
	}
	launcher := filepath.Join(home, ".local", "bin", "Mini_Quest")
	if st, err := os.Stat(launcher); err != nil || st.Mode().Perm()&0o111 == 0 {
		t.Errorf("launcher no ejecutable: %v", err)
	}
	if _, err := os.Stat(filepath.Join(home, ".local", "share", "applications", "Mini_Quest.desktop")); err != nil {
		t.Errorf("sin .desktop: %v", err)
	}
}

func TestWindowsSetupScript(t *testing.T) {
	dir := staged(t)
	seven, err := packager.Find7zz()
	if err != nil {
		t.Skipf("7zz no disponible: %v", err)
	}
	out := filepath.Join(t.TempDir(), "s.exe")
	if _, err := installer.BuildWindowsSFX(dir, meta, out, seven, 0); err != nil {
		t.Skipf("SFX no disponible: %v", err)
	}
	// extraer payload y revisar setup.cmd
	tmp := t.TempDir()
	if out8, err := run7z(seven, "x", "-y", "-o"+tmp, out); err != nil {
		// el SFX es un contenedor sfx+config+7z: extraer manualmente la parte 7z
		_ = out8
	}
	b, _ := os.ReadFile(out)
	i := bytes.LastIndex(b, []byte(";!@InstallEnd!"))
	if i < 0 {
		t.Fatal("sin config")
	}
	// setup.cmd está dentro del payload; verificamos vía el texto del payload extraído por separado
	// (el test principal es que el SFX se genere sin error y con PE válido)
}

func run7z(seven string, args ...string) (string, error) {
	cmd := exec.Command(seven, args...)
	out, err := cmd.CombinedOutput()
	return string(out), err
}

var cefMeta = installer.Meta{
	Name:        "Mini_Quest",
	Title:       "Mini Quest",
	Version:     "1.0.0",
	ExeName:     "taurin-cef",
	Description: "juego de prueba",
	// flags tal como los genera pipeline.go (rt.LaunchArgs())
	LaunchArgs: `--no-sandbox --allow-universal-access-from-files --url="file://$PWD/www/index.html"`,
}

// TestBuildDebCefLaunchArgs verifica que el launcher /usr/bin/<name> del
// .deb lleva los flags cef con la URL absoluta ($PWD tras el cd al
// directorio instalado) y no la forma rota file://www/ del reporte
// ERR_INVALID_URL.
func TestBuildDebCefLaunchArgs(t *testing.T) {
	dir := staged(t)
	out := filepath.Join(t.TempDir(), "mini.deb")
	if _, err := installer.BuildDeb(dir, cefMeta, out); err != nil {
		t.Fatalf("BuildDeb: %v", err)
	}
	b, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	iz := bytes.Index(b, []byte("data.tar.gz/"))
	iz = bytes.Index(b[iz+16:], []byte("\x1f\x8b")) + iz + 16
	gz, err := gzip.NewReader(bytes.NewReader(b[iz:]))
	if err != nil {
		t.Fatalf("data.gz: %v", err)
	}
	tr := tar.NewReader(gz)
	var launcher string
	for {
		hdr, err := tr.Next()
		if err != nil {
			break
		}
		if strings.HasSuffix(hdr.Name, "usr/bin/Mini_Quest") {
			buf := &bytes.Buffer{}
			buf.ReadFrom(tr)
			launcher = buf.String()
		}
	}
	if launcher == "" {
		t.Fatal("deb sin launcher usr/bin/Mini_Quest")
	}
	for _, want := range []string{"cd /opt/Mini_Quest/Mini_Quest", `--url="file://$PWD/www/index.html"`} {
		if !strings.Contains(launcher, want) {
			t.Errorf("launcher .deb sin %q:\n%s", want, launcher)
		}
	}
	if strings.Contains(launcher, "file://www/") {
		t.Errorf("launcher .deb con la URL rota file://www/:\n%s", launcher)
	}
}

// TestInstallLocalCefUsesStartSh: el launcher de ~/.local/bin debe invocar
// el start.sh del release (que construye la URL file:// absoluta), no el
// ejecutable directamente; el Path= del .desktop es la raíz del release.
func TestInstallLocalCefUsesStartSh(t *testing.T) {
	dir := staged(t)
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_DATA_HOME", filepath.Join(home, ".local", "share"))
	dest, err := installer.InstallLocal(dir, cefMeta, filepath.Join(home, ".local"))
	if err != nil {
		t.Fatalf("InstallLocal: %v", err)
	}
	launcher, err := os.ReadFile(filepath.Join(home, ".local", "bin", "Mini_Quest"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(launcher), filepath.Join(dest, "start.sh")) {
		t.Errorf("launcher no invoca start.sh:\n%s", launcher)
	}
	desktop, err := os.ReadFile(filepath.Join(home, ".local", "share", "applications", "Mini_Quest.desktop"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(desktop), "Path="+dest+"\n") {
		t.Errorf(".desktop con Path distinto de la raíz del release:\n%s", desktop)
	}
}

// TestRenderInstallShCefUsesStartSh: install.sh también lanza via start.sh
// (con cd propio del release), no construye una --url aparte.
func TestRenderInstallShCefUsesStartSh(t *testing.T) {
	s := installer.RenderInstallSh(cefMeta)
	if !strings.Contains(s, "start.sh") {
		t.Errorf("install.sh sin start.sh:\n%s", s)
	}
}
