package pipeline_test

import (
	"context"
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
