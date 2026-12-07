package pipeline_test

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/reaver961025/mvforge/internal/fixture"
	"github.com/reaver961025/mvforge/pkg/config"
	"github.com/reaver961025/mvforge/pkg/pipeline"
)

// TestRunCoreUpgrade verifica el paso 3c: el core actualizado se trasplanta
// al staging y el evento/paso 'core' queda registrado en el resultado.
func TestRunCoreUpgrade(t *testing.T) {
	if testing.Short() {
		t.Skip("short mode")
	}
	m := fixture.New(t.TempDir())
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, "third_party", "avifenc", "linux-amd64", "avifenc")); err != nil {
		t.Skip("avifenc vendored no disponible")
	}
	t.Setenv("MVFORGE_THIRD_PARTY", filepath.Join(root, "third_party"))

	// fuente de core actualizado: carpeta plana con js/ (sin index.html)
	src := t.TempDir()
	if err := os.MkdirAll(filepath.Join(src, "js", "libs"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(src, "js", "rpg_core.js"),
		[]byte("Utils.RPGMAKER_VERSION = '9.9.9';\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(src, "js", "libs", "pixi.js"),
		[]byte("PIXI.VERSION = '8.0.4';\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	var events []pipeline.Event
	cfg := config.Default()
	cfg.Core.UpgradeDir = src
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
		t.Fatalf("pipeline.Run: %v", err)
	}
	if res.Core == nil || res.Core.Files != 2 || res.Core.PixiTo != "8.0.4" {
		t.Fatalf("Core = %+v", res.Core)
	}
	stagedPixi, err := os.ReadFile(filepath.Join(res.StagingDir, "js", "libs", "pixi.js"))
	if err != nil || string(stagedPixi) != "PIXI.VERSION = '8.0.4';\n" {
		t.Errorf("pixi.js del staging = %q err=%v", stagedPixi, err)
	}
	if idx, err := os.ReadFile(filepath.Join(res.StagingDir, "index.html")); err != nil ||
		!contains(string(idx), "js/libs/pixi.js") {
		t.Errorf("index.html del staging sin pixi.js (err=%v)", err)
	}
	sawCore := false
	for _, e := range events {
		if e.Step == "core" {
			sawCore = true
		}
	}
	if !sawCore {
		t.Error("sin eventos del paso core")
	}
	// el proyecto fuente no fue tocado
	if _, err := os.Stat(filepath.Join(m.Root, "js", "libs", "pixi.js")); !os.IsNotExist(err) {
		t.Error("el proyecto fuente recibió el core")
	}
}

func contains(s, sub string) bool {
	return len(s) >= len(sub) && (s == sub || len(sub) == 0 || indexOf(s, sub) >= 0)
}

func indexOf(s, sub string) int {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return i
		}
	}
	return -1
}
