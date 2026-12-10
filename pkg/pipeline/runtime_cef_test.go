package pipeline_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/reaver961025/mvforge/internal/fixture"
	"github.com/reaver961025/mvforge/pkg/config"
	"github.com/reaver961025/mvforge/pkg/pipeline"
)

// mkCefThirdParty arma third_party temporal con taurin-cef (linux) y el
// avifenc vendored si está disponible.
func mkCefThirdParty(t *testing.T) (string, bool) {
	t.Helper()
	dir := t.TempDir()
	bin := filepath.Join(dir, "taurin-bin", "linux", "taurin-cef")
	os.MkdirAll(filepath.Dir(bin), 0o755)
	if err := os.WriteFile(bin, []byte("#!/bin/sh\n# mvforge test runtime\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	ok := true
	if root, err := filepath.Abs("../.."); err == nil {
		real := filepath.Join(root, "third_party", "avifenc", "linux-amd64", "avifenc")
		if _, err := os.Stat(real); err == nil {
			os.MkdirAll(filepath.Join(dir, "avifenc", "linux-amd64"), 0o755)
			os.Symlink(real, filepath.Join(dir, "avifenc", "linux-amd64", "avifenc"))
		} else {
			ok = false
		}
		// el empaquetado portable necesita 7zz
		if seven := filepath.Join(root, "third_party", "7zz", "7zz"); fileExists(seven) {
			os.MkdirAll(filepath.Join(dir, "7zz"), 0o755)
			os.Symlink(seven, filepath.Join(dir, "7zz", "7zz"))
		} else {
			ok = false
		}
	}
	t.Setenv("MVFORGE_THIRD_PARTY", dir)
	return dir, ok
}

func mkCefBundle(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	for _, f := range []string{"libcef.so", "icudtl.dat", "cef.pak"} {
		if err := os.WriteFile(filepath.Join(dir, f), []byte("mvforge-test"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

// TestRunRuntimeCef verifica la selección del runtime: cef exige binario y
// bundle, los instala junto al lanzador y reporta el engine elegido.
func TestRunRuntimeCef(t *testing.T) {
	if testing.Short() {
		t.Skip("short mode")
	}
	// aislar el caché de cefvendor del usuario (XDG_CACHE_HOME→tmp): el
	// test fuerza el camino "sin cef_dir" y no debe heredar un caché real
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	if _, ok := mkCefThirdParty(t); !ok {
		t.Skip("avifenc vendored no disponible")
	}
	m := fixture.New(t.TempDir())
	bundle := mkCefBundle(t)

	var events []pipeline.Event
	run := func(cfg config.Config) (*pipeline.Result, error) {
		events = nil
		return pipeline.Run(context.Background(), pipeline.Options{
			ProjectPath: m.Root,
			Cfg:         cfg,
			Platform:    "linux",
			Formats:     []string{"portable"},
			OutputDir:   t.TempDir(),
			WorkDir:     t.TempDir(),
			Report:      func(e pipeline.Event) { events = append(events, e) },
		})
	}

	// cef sin cef_dir → error claro
	cfg := config.Default()
	cfg.Runtime.Engine = "cef"
	if _, err := run(cfg); err == nil || !strings.Contains(err.Error(), "cef_dir") {
		t.Errorf("cef sin bundle: err = %v", err)
	}
	// cef con bundle inválido → error que lista los faltantes
	cfg.Runtime.CefDir = t.TempDir()
	if _, err := run(cfg); err == nil || !strings.Contains(err.Error(), "libcef.so") {
		t.Errorf("cef con bundle inválido: err = %v", err)
	}
	// cef completo: instala binario + Chromium y reporta el engine
	cfg.Runtime.CefDir = bundle
	res, err := run(cfg)
	if err != nil {
		t.Fatalf("pipeline.Run cef: %v", err)
	}
	if res.RuntimeEngine != "cef" {
		t.Errorf("RuntimeEngine = %q", res.RuntimeEngine)
	}
	if res.Runtime == nil || res.Runtime.Engine != "cef" {
		t.Errorf("Runtime = %+v", res.Runtime)
	}
	// el ensamblado deja el bundle CEF junto al lanzador: lo buscamos en
	// todo el work dir (el nombre del gameDir depende del empaquetador)
	found := 0
	_ = filepath.WalkDir(filepath.Dir(res.StagingDir), func(p string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() && (d.Name() == "libcef.so" || d.Name() == "cef.pak" || d.Name() == "icudtl.dat") {
			found++
		}
		return nil
	})
	if found < 3 {
		t.Errorf("release cef sin el bundle CEF (archivos=%d)", found)
	}
	sawCef := false
	for _, e := range events {
		if e.Step == "runtime" && strings.Contains(e.Detail, "cef") {
			sawCef = true
		}
	}
	if !sawCef {
		t.Error("sin evento runtime cef")
	}
	// el release instala taurin-cef (no "taurin") y el launcher lleva los
	// switches CEF del runtime
	var launcher []byte
	var launcherPath string
	_ = filepath.WalkDir(filepath.Dir(res.StagingDir), func(p string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			switch d.Name() {
			case "start.sh":
				launcher, _ = os.ReadFile(p)
				launcherPath = p
			case "taurin-cef":
				return nil // presente
			}
		}
		return nil
	})
	if launcherPath == "" {
		t.Fatal("release cef sin start.sh")
	}
	for _, want := range []string{"--no-sandbox", "--allow-universal-access-from-files", `--url="file://$PWD/www/index.html"`, "taurin-cef"} {
		if !strings.Contains(string(launcher), want) {
			t.Errorf("start.sh cef sin %q: %s", want, launcher)
		}
	}
	// la URL rota del reporte ERR_INVALID_URL no debe volver (host www)
	if strings.Contains(string(launcher), "file://www/") {
		t.Errorf("start.sh cef con la URL rota file://www/: %s", launcher)
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(launcherPath), "taurin-cef")); err != nil {
		t.Errorf("release cef sin ejecutable taurin-cef: %v", err)
	}

	// wry (default) no cambia: sin binario wry en el third_party temporal,
	// el pipeline empaca solo el juego y el engine reportado es wry
	mkCefThirdParty(t) // regenera terceros (el binario cef queda, wry no)
	cfg2 := config.Default()
	res2, err := run(cfg2)
	if err != nil {
		t.Fatalf("pipeline.Run wry: %v", err)
	}
	if res2.RuntimeEngine != "wry" || res2.Runtime != nil {
		t.Errorf("wry default: engine=%q runtime=%+v", res2.RuntimeEngine, res2.Runtime)
	}
}

// TestRunRuntimeCefVendorized verifica el camino nuevo de v0.9.0: sin
// [runtime] cef_dir, mvforge usa la distribución CEF vendorizada en
// third_party/cef/packages (los trozos del fixture los parte el paquete
// cefvendor) y el release sale con el Chromium embebido igual.
func TestRunRuntimeCefVendorized(t *testing.T) {
	if testing.Short() {
		t.Skip("short mode")
	}
	// ídem TestRunRuntimeCef: sin caché global heredado
	t.Setenv("XDG_CACHE_HOME", t.TempDir())
	dir, ok := mkCefThirdParty(t)
	if !ok {
		t.Skip("avifenc vendored no disponible")
	}
	// vendoriza los paquetes CEF (fixture partido en .partNN + SHA256SUMS)
	raw, err := os.ReadFile(filepath.Join("..", "..", "pkg", "cefvendor", "testdata", "fixture_linux64.tar.bz2"))
	if err != nil {
		t.Fatal(err)
	}
	half := len(raw) / 2
	base := "cef_binary_9.9.9+gtest+chromium-99.0.9999.0_linux64_minimal.tar.bz2"
	pkg := filepath.Join(dir, "cef", "packages")
	os.MkdirAll(pkg, 0o755)
	os.WriteFile(filepath.Join(pkg, base+".part00"), raw[:half], 0o644)
	os.WriteFile(filepath.Join(pkg, base+".part01"), raw[half:], 0o644)
	os.WriteFile(filepath.Join(pkg, "SHA256SUMS"), []byte(sha256hex(raw)+"  "+base+"\n"), 0o644)
	// caché aislada
	t.Setenv("XDG_CACHE_HOME", filepath.Join(dir, "cache"))

	m := fixture.New(t.TempDir())
	cfg := config.Default()
	cfg.Runtime.Engine = "cef" // sin CefDir: debe usar el vendorizado
	var events []pipeline.Event
	res, err := pipeline.Run(context.Background(), pipeline.Options{
		ProjectPath: m.Root,
		Cfg:         cfg,
		Platform:    "linux",
		Formats:     []string{"portable"},
		OutputDir:   t.TempDir(),
		WorkDir:     t.TempDir(),
		Report:      func(e pipeline.Event) { events = append(events, e) },
	})
	if err != nil {
		t.Fatalf("pipeline.Run cef vendorizado: %v", err)
	}
	if res.RuntimeEngine != "cef" {
		t.Errorf("RuntimeEngine = %q", res.RuntimeEngine)
	}
	sawVendor := false
	for _, e := range events {
		if e.Step == "runtime" && strings.Contains(e.Detail, "vendorizado") {
			sawVendor = true
		}
	}
	if !sawVendor {
		t.Error("sin evento de CEF vendorizado")
	}
	found := 0
	_ = filepath.WalkDir(filepath.Dir(res.StagingDir), func(p string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() && (d.Name() == "libcef.so" || d.Name() == "cef.pak") {
			found++
		}
		return nil
	})
	if found < 2 {
		t.Errorf("release con CEF vendorizado sin el bundle (archivos=%d)", found)
	}
}

func sha256hex(b []byte) string {
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}
