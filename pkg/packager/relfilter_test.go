package packager

import (
	"os"
	"path/filepath"
	"testing"
)

// TestCopyTreeFiltersNonGameFiles es la regresión del release de Claire's
// Quest que se publicó con la caché AVIF (www/.mvforge-cache/, ~88 MB) y
// basura del proyecto de entrada (www/README.md, www/package.json,
// www/.gitignore) dentro del 7z. Nada de eso debe sobrevivir a una copia a
// release.
func TestCopyTreeFiltersNonGameFiles(t *testing.T) {
	src := t.TempDir()
	dst := t.TempDir()

	mk := func(rel, content string) {
		p := filepath.Join(src, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	// juego
	mk("index.html", "<html></html>")
	mk("js/main.js", "SceneManager.run()")
	mk("data/Map001.json", "{}")
	mk("audio/bgm/theme.ogg", "OggS")
	mk("img/pictures/hero.avif", "AVIF")
	// basura que llevaba el release publicado
	mk(".mvforge-cache/avif/abc.avif", "AVIF-cached")
	mk(".mvforge-cache/avif/abc.json", "{}")
	mk("README.md", "# doc del autor")
	mk("package.json", `{}`)
	mk(".gitignore", "node_modules")
	mk("Thumbs.db", "junk")
	// basura en subcarpetas también
	mk("js/.DS_Store", "junk")
	mk("img/notes.md", "junk")
	mk("node_modules/dep/index.js", "junk")

	if err := copyTree(src, dst); err != nil {
		t.Fatal(err)
	}

	want := []string{"index.html", "js/main.js", "data/Map001.json",
		"audio/bgm/theme.ogg", "img/pictures/hero.avif"}
	for _, rel := range want {
		if _, err := os.Stat(filepath.Join(dst, rel)); err != nil {
			t.Errorf("falta el fichero del juego %s: %v", rel, err)
		}
	}
	junk := []string{".mvforge-cache", "README.md", "package.json",
		".gitignore", "Thumbs.db", "js/.DS_Store", "img/notes.md",
		"node_modules"}
	for _, rel := range junk {
		if _, err := os.Stat(filepath.Join(dst, rel)); err == nil {
			t.Errorf("la basura %s llegó al release", rel)
		}
	}
}
