package corecheck_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/reaver961025/mvforge/internal/fixture"
	"github.com/reaver961025/mvforge/pkg/corecheck"
)

// writeCoreStub creates minimal engine files that declare versions.
func writeCoreStub(t *testing.T, root, mvVer, pixiDecl string, extraCore []string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(root, "js", "libs"), 0o755); err != nil {
		t.Fatal(err)
	}
	core := ""
	if mvVer != "" {
		core = "Utils.RPGMAKER_NAME = 'MV';\nUtils.RPGMAKER_VERSION = '" + mvVer + "';\n"
	}
	if err := os.WriteFile(filepath.Join(root, "js", "rpg_core.js"), []byte(core), 0o644); err != nil {
		t.Fatal(err)
	}
	if pixiDecl != "" {
		if err := os.WriteFile(filepath.Join(root, "js", "libs", "pixi.js"), []byte(pixiDecl), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for _, f := range extraCore {
		if err := os.WriteFile(filepath.Join(root, "js", f), []byte("// core "+f+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func TestDetectStockAndUpdated(t *testing.T) {
	// fixture mínimo: sin versiones declaradas → ceros, sin error
	m := fixture.New(t.TempDir())
	info := corecheck.Detect(m.Root)
	if info.RpgMakerVersion != "" || info.PixiVersion != "" || info.Updated {
		t.Errorf("fixture = %+v", info)
	}
	if len(info.CoreFiles) != 2 {
		t.Errorf("CoreFiles = %v", info.CoreFiles)
	}

	// stock MV 1.6.2 + pixi 4.5.6 (UMD `version:`)
	writeCoreStub(t, m.Root, "1.6.2", "version: '4.5.6',", nil)
	info = corecheck.Detect(m.Root)
	if info.RpgMakerVersion != "1.6.2" || info.PixiVersion != "4.5.6" || info.Updated {
		t.Errorf("stock = %+v", info)
	}
	if !strings.Contains(info.Summary(), "MV/MZ 1.6.2 · pixi 4.5.6") {
		t.Errorf("summary = %s", info.Summary())
	}

	// rebuild pixi 5 (kins-dev style, MV 1.6.2.1)
	writeCoreStub(t, m.Root, "1.6.2.1", "PIXI.VERSION = '5.3.3';", []string{"rpg_managers.js"})
	info = corecheck.Detect(m.Root)
	if !info.Updated || info.PixiMajor != 5 || info.RpgMakerVersion != "1.6.2.1" {
		t.Errorf("pixi5 = %+v", info)
	}

	// migración RPG-MV-Ace: pixi v8
	writeCoreStub(t, m.Root, "1.6.2.1", "PixiJS v8.0.4 - pixi.js", nil)
	info = corecheck.Detect(m.Root)
	if !info.Updated || info.PixiMajor != 8 || info.PixiVersion != "8.0.4" {
		t.Errorf("pixi8 = %+v", info)
	}
}
