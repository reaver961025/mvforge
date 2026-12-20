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

// prepare creates the mini project, simulates AVIF conversion (deletes PNGs,
// writes .avif twins) and runs the rewrite.
func prepare(t *testing.T) string {
	t.Helper()
	m := fixture.New(t.TempDir())
	// simulate conversion: img/png -> img/avif
	err := filepath.Walk(filepath.Join(m.Root, "img"), func(p string, info os.FileInfo, err error) error {
		if err != nil || info.IsDir() {
			return nil
		}
		if strings.HasSuffix(strings.ToLower(p), ".png") {
			avif := strings.TrimSuffix(p, ".png") + ".avif"
			if err := os.Rename(p, avif); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	st, err := refrewrite.Rewrite(m.Root, engine.Get(engine.MV))
	if err != nil {
		t.Fatalf("Rewrite: %v", err)
	}
	if st.FilesChanged == 0 {
		t.Fatal("no files changed")
	}
	return m.Root
}

func TestEngineLoaderPatched(t *testing.T) {
	root := prepare(t)
	b, err := os.ReadFile(filepath.Join(root, "js", "rpg_managers.js"))
	if err != nil {
		t.Fatal(err)
	}
	src := string(b)
	if !strings.Contains(src, `+ '.avif'`) {
		t.Errorf("loader not patched:\n%s", src)
	}
	if strings.Contains(src, `+ '.png'`) {
		t.Errorf("old loader suffix still present:\n%s", src)
	}
	if !strings.Contains(src, `Graphics.setLoadingImage('img/system/Loading.avif')`) {
		t.Errorf("Loading.png literal not rewritten:\n%s", src)
	}
}

func TestIgnoreListAndPluginLiterals(t *testing.T) {
	root := prepare(t)
	core, err := os.ReadFile(filepath.Join(root, "js", "rpg_core.js"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(core), `"img/system/Window.avif"`) {
		t.Errorf("Decrypter._ignoreList not rewritten:\n%s", core)
	}

	plug, err := os.ReadFile(filepath.Join(root, "js", "plugins", "SomePlugin.js"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(plug), `"img/system/Loading.avif"`) {
		t.Errorf("plugin literal not rewritten:\n%s", plug)
	}
}

func TestDataJSONLiterals(t *testing.T) {
	root := prepare(t)
	// Map001 references "Event2" (extension-less, nothing to change) but
	// plugins.js holds "Picture":"Event2" (also extension-less). Rewrite
	// anything with an explicit extension: simulate a plugin param with ext.
	pjs := filepath.Join(root, "js", "plugins.js")
	if err := os.WriteFile(pjs, []byte(`var $plugins = [
 {"name":"SomePlugin","status":true,"parameters":{"Picture":"Event2.png"}}
];`), 0o644); err != nil {
		t.Fatal(err)
	}
	st, err := refrewrite.Rewrite(mk(t, root), engine.Get(engine.MV))
	if err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(pjs)
	if !strings.Contains(string(b), `"Event2.avif"`) {
		t.Errorf("plugins.js literal not rewritten:\n%s", b)
	}
	if st.Replacements == 0 {
		t.Error("Replacements == 0")
	}
}

func mk(t *testing.T, root string) string { return root }

func TestNoRewriteForUnrelatedPNG(t *testing.T) {
	root := prepare(t)
	// "Boat.png" does NOT exist as avif (we never created img/characters Boat)
	p := filepath.Join(root, "js", "plugins", "Community_Basic.js")
	os.WriteFile(p, []byte(`var x = "Boat.png"; var y = "IconSet.png";`), 0o644)
	_, err := refrewrite.Rewrite(root, engine.Get(engine.MV))
	if err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(p)
	src := string(b)
	if !strings.Contains(src, `"Boat.png"`) {
		t.Error("unrelated Boat.png should stay untouched")
	}
	if !strings.Contains(src, `"IconSet.avif"`) {
		t.Error("IconSet.png should have been rewritten")
	}
}

func TestIdempotent(t *testing.T) {
	root := prepare(t)
	_, err := refrewrite.Rewrite(root, engine.Get(engine.MV))
	if err != nil {
		t.Fatal(err)
	}
	st2, err := refrewrite.Rewrite(root, engine.Get(engine.MV))
	if err != nil {
		t.Fatal(err)
	}
	if st2.FilesChanged != 0 {
		t.Errorf("second run changed %d files; rewrite is not idempotent", st2.FilesChanged)
	}
}
