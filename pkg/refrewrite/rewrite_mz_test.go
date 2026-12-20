// Tests de la reescritura de referencias sobre un proyecto MZ: el parche
// del loader usa Utils.encodeURI (no encodeURIComponent) y el audioFileExt
// de MZ solo declara ".ogg".
package refrewrite_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/reaver961025/mvforge/internal/fixture"
	"github.com/reaver961025/mvforge/pkg/engine"
	"github.com/reaver961025/mvforge/pkg/refrewrite"
)

// prepareMZ crea el proyecto MZ, simula la conversión AVIF (borra los PNG y
// escribe .avif) y devuelve la raíz.
func prepareMZ(t *testing.T) string {
	t.Helper()
	m := fixture.NewMZ(t.TempDir())
	err := filepath.Walk(filepath.Join(m.Root, "img"), func(p string, info os.FileInfo, err error) error {
		if err != nil || info.IsDir() {
			return err
		}
		if strings.HasSuffix(p, ".png") {
			avif := strings.TrimSuffix(p, ".png") + ".avif"
			if err := os.WriteFile(avif, []byte("avif"), 0o644); err != nil {
				return err
			}
			return os.Remove(p)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return m.Root
}

func TestRewriteMZLoader(t *testing.T) {
	root := prepareMZ(t)
	spec := engine.Get(engine.MZ)
	st, err := refrewrite.Rewrite(root, spec)
	if err != nil {
		t.Fatal(err)
	}

	// el core de MZ quedó parcheado a .avif
	b, err := os.ReadFile(filepath.Join(root, "js", "rmmz_managers.js"))
	if err != nil {
		t.Fatal(err)
	}
	src := string(b)
	if !strings.Contains(src, `Utils.encodeURI(filename) + ".avif"`) {
		t.Errorf("loader MZ sin parchear:\n%s", src)
	}
	if strings.Contains(src, ".png") {
		t.Errorf("quedan .png en rmmz_managers.js:\n%s", src)
	}
	if len(st.EnginePatches) == 0 {
		t.Error("sin engine patches reportados")
	}

	// idempotente
	st2, err := refrewrite.Rewrite(root, spec)
	if err != nil {
		t.Fatal(err)
	}
	if st2.Replacements != 0 || st2.FilesChanged != 0 {
		t.Errorf("segunda pasada no idempotente: %+v", st2)
	}
}

// TestRewriteMZDoesNotTouchMV: el Spec MZ no debe parchear un patrón MV
// (encodeURIComponent) ni viceversa — discriminación de motor real.
func TestRewriteMZDoesNotTouchMV(t *testing.T) {
	root := prepareMZ(t)
	managers := filepath.Join(root, "js", "rmmz_managers.js")

	// pasar el Spec MV a un proyecto MZ: el loader MZ (Utils.encodeURI)
	// NO se parchea.
	if _, err := refrewrite.Rewrite(root, engine.Get(engine.MV)); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(managers)
	if !strings.Contains(string(b), `+ ".png"`) {
		t.Errorf("el Spec MV parcheó un loader MZ (no debería):\n%s", string(b))
	}
}

func TestRewriteAudioMZ(t *testing.T) {
	root := prepareMZ(t)
	spec := engine.Get(engine.MZ)

	// audio final .mp3: audioFileExt de MZ (return ".ogg") se reescribe a .mp3
	st, err := refrewrite.RewriteAudio(root, spec, ".mp3")
	if err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(filepath.Join(root, "js", "rmmz_managers.js"))
	if err != nil {
		t.Fatal(err)
	}
	src := string(b)
	if !strings.Contains(src, `return ".mp3"`) {
		t.Errorf("audioFileExt MZ sin parchear a .mp3:\n%s", src)
	}
	if strings.Contains(src, `".ogg"`) {
		t.Errorf("quedó el literal .ogg en audioFileExt MZ:\n%s", src)
	}
	if len(st.EnginePatches) == 0 {
		t.Error("sin engine patches de audio reportados")
	}
}
