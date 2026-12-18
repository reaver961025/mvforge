package relfilter

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAuditRootFilesDropsUnreferencedPreset(t *testing.T) {
	root := t.TempDir()
	mk := func(rel, content string) {
		p := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	// juego mínimo: index.html + js + data
	mk("index.html", "<html><script src=js/main.js></script></html>")
	mk("js/main.js", "SceneManager.run();")
	mk("js/plugins.js", `{"name":"Foo"}`)
	mk("data/System.json", `{"gameTitle":"T"}`)
	// preset del generador del editor, sin ninguna referencia (caso real:
	// Claire.json en el proyecto de entrada)
	mk("Claire.json", `{"male":[{"layer":["body"]}]}`)
	// fichero de la raíz SÍ referenciado desde un plugin (se queda)
	mk("credits.json", `[]`)
	mk("js/plugin_x.js", `fetch("credits.json")`)
	// directorios: no se tocan
	mk("img/pictures/x.avif", "AVIF")
	mk("audio/bgm/y.ogg", "OggS")
	mk("movies/intro.webm", "WEBM")

	var msgs []string
	removed := AuditRootFiles(root, func(m string) { msgs = append(msgs, m) })

	if len(removed) != 1 || removed[0] != "Claire.json" {
		t.Errorf("removed = %v, want [Claire.json] (msgs=%v)", removed, msgs)
	}
	if _, err := os.Stat(filepath.Join(root, "Claire.json")); !os.IsNotExist(err) {
		t.Error("Claire.json sigue en staging")
	}
	for _, keep := range []string{"index.html", "credits.json",
		"js/main.js", "data/System.json", "img/pictures/x.avif",
		"audio/bgm/y.ogg", "movies/intro.webm"} {
		if _, err := os.Stat(filepath.Join(root, keep)); err != nil {
			t.Errorf("falta %s: %v", keep, err)
		}
	}
	if len(msgs) != 1 || !strings.Contains(msgs[0], "Claire.json") {
		t.Errorf("report = %v", msgs)
	}
}

func TestAuditRootFilesKeepsEngineEntry(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "index.html"), []byte("<html>"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "package.json"), []byte(`{}`), 0o644); err != nil {
		t.Fatal(err)
	}
	// package.json está en la lista de basura: el audit no lo mira (lo
	// excluye copyTree), pero tampoco debe restaurar/referenciar nada.
	removed := AuditRootFiles(root, nil)
	if len(removed) != 0 {
		t.Errorf("removed = %v, want []", removed)
	}
	if _, err := os.Stat(filepath.Join(root, "index.html")); err != nil {
		t.Error("index.html eliminado por error")
	}
}
