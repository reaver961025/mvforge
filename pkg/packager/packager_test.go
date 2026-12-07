package packager_test

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/reaver961025/mvforge/internal/fixture"
	"github.com/reaver961025/mvforge/pkg/packager"
)

func fakeRuntime(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	name := "taurin"
	if runtime.GOOS == "windows" {
		name = "taurin.exe"
	}
	p := filepath.Join(dir, name)
	os.WriteFile(p, []byte("#!/bin/sh\nFAKE_RUNTIME\n"), 0o755)
	return p
}

func TestSanitizeTitle(t *testing.T) {
	cases := map[string]string{
		"Claire's Quest":  "Claire's_Quest",
		"a/b\\c:d*e?f\"g": "a_b_c_d_e_f_g",
		"":                "Game",
		"  Mini Quest  ":  "Mini_Quest",
	}
	for in, want := range cases {
		if got := packager.SanitizeTitle(in); got != want {
			t.Errorf("SanitizeTitle(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestStageLayout(t *testing.T) {
	m := fixture.New(t.TempDir())
	release := t.TempDir()
	gameDir, err := packager.Stage(release, m.Root, packager.Options{
		Platform:      "linux",
		GameTitle:     "Mini Quest",
		RuntimeExe:    fakeRuntime(t),
		RuntimeLibDir: "",
	})
	if err != nil {
		t.Fatalf("Stage: %v", err)
	}
	want := filepath.Join(release, "Mini_Quest")
	if gameDir != want {
		t.Errorf("gameDir = %q, want %q", gameDir, want)
	}
	for _, f := range []string{
		"www/index.html",
		"www/js/main.js",
		"taurin",
		"start.sh",
	} {
		if _, err := os.Stat(filepath.Join(gameDir, filepath.FromSlash(f))); err != nil {
			t.Errorf("falta %s: %v", f, err)
		}
	}
	// el ejecutable y el launcher son ejecutables
	st, _ := os.Stat(filepath.Join(gameDir, "start.sh"))
	if st.Mode().Perm()&0o111 == 0 {
		t.Error("start.sh no es ejecutable")
	}
	// el proyecto fuente no fue modificado
	if _, err := os.Stat(filepath.Join(m.Root, "img", "system", "Window.png")); err != nil {
		t.Errorf("proyecto fuente modificado: %v", err)
	}
}

func TestCompress7z(t *testing.T) {
	if testing.Short() {
		t.Skip("short mode")
	}
	m := fixture.New(t.TempDir())
	release := t.TempDir()
	gameDir, err := packager.Stage(release, m.Root, packager.Options{
		Platform:   "linux",
		GameTitle:  "Mini Quest",
		RuntimeExe: fakeRuntime(t),
	})
	if err != nil {
		t.Fatal(err)
	}
	archive, err := packager.Compress7z(gameDir, 9)
	if err != nil {
		t.Skipf("7zz no disponible en este entorno: %v", err)
	}
	st, err := os.Stat(archive)
	if err != nil || st.Size() < 100 {
		t.Fatalf("archivo 7z inválido: %v %v", err, st)
	}
	if !strings.HasSuffix(archive, "Mini_Quest.7z") {
		t.Errorf("archive = %q", archive)
	}
	n, size := packager.Compress(gameDir)
	if n < 10 || size < 1000 {
		t.Errorf("conteo raro: n=%d size=%d", n, size)
	}
}

func TestStageWindowsLauncher(t *testing.T) {
	m := fixture.New(t.TempDir())
	release := t.TempDir()
	gameDir, err := packager.Stage(release, m.Root, packager.Options{
		Platform:   "windows",
		GameTitle:  "Mini Quest",
		RuntimeExe: filepath.Join(t.TempDir(), "taurin.exe"),
	})
	if err != nil {
		// falta crear el exe falso
		exe := filepath.Join(t.TempDir(), "taurin.exe")
		os.WriteFile(exe, []byte("MZ"), 0o755)
		gameDir, err = packager.Stage(release, m.Root, packager.Options{
			Platform:   "windows",
			GameTitle:  "Mini Quest",
			RuntimeExe: exe,
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	for _, f := range []string{"taurin.exe", "start.bat"} {
		if _, err := os.Stat(filepath.Join(gameDir, f)); err != nil {
			t.Errorf("falta %s: %v", f, err)
		}
	}
}
