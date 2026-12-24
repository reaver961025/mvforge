package casefix_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/reaver961025/mvforge/pkg/casefix"
)

// write helper: crea archivos bajo root con el contenido dado.
func write(t *testing.T, root, rel, content string) {
	t.Helper()
	p := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

// Escenario real del juego: MOG_SceneMenu define wrappers con carpeta fija
// y los llama con cabezas compuestas ("actor_" + id, "Com_" + name). El
// disco tiene Actor_1.png (mayúscula) y el runtime pedirá actor_1.avif.
func TestWrapperHeadAlias(t *testing.T) {
	root := t.TempDir()
	write(t, root, "index.html", "<html></html>")
	write(t, root, "data/System.json", `{"gameTitle":"t"}`)
	write(t, root, "js/plugins/MOG_SceneMenu.js", `
ImageManager.loadMenusFaces3 = function (filename) {
	return this.loadBitmap('img/menus/faces/faces3/', filename, 0, true);
};
Scene_Menu.prototype.createCharStatus = function () {
	this._char = new Sprite(ImageManager.loadMenusFaces3("actor_" + this._actor._actorId));
};
`)
	// el disco (tras conversión AVIF real sería .avif; el paquete acepta .png)
	write(t, root, "img/menus/faces/faces3/Actor_1.avif", "x")

	rep, err := casefix.Fix(root)
	if err != nil {
		t.Fatal(err)
	}
	// debe existir img/menus/faces/faces3/actor_1.avif apuntando al original
	alias := filepath.Join(root, "img/menus/faces/faces3/actor_1.avif")
	if _, err := os.Stat(alias); err != nil {
		t.Fatalf("alias actor_1.avif no creado; aliases=%v err=%v", rep.Aliases, err)
	}
	found := false
	for _, a := range rep.Aliases {
		if strings.Contains(a, "actor_1") && strings.Contains(a, "Actor_1") {
			found = true
		}
	}
	if !found {
		t.Errorf("alias no reportado: %v", rep.Aliases)
	}
	// idempotente: segunda pasada no añade nada
	rep2, err := casefix.Fix(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(rep2.Aliases) != 0 {
		t.Errorf("segunda pasada creó %d alias extra (debe ser idempotente): %v", len(rep2.Aliases), rep2.Aliases)
	}
}

// Escenario FileRename: el parámetro del plugin (JSON-en-JSON escapado)
// mapea el comando traducido "Load" al archivo "load.png_" del disco. El
// literal "Load" del parámetro debe aliasear load.png.
func TestLiteralCaseAlias(t *testing.T) {
	root := t.TempDir()
	write(t, root, "index.html", "<html></html>")
	write(t, root, "data/System.json", `{"gameTitle":"t"}`)
	write(t, root, "js/plugins.js", `
var $plugins = [{
  "name": "MOG_SceneMenu_FileRename",
  "status": true,
  "parameters": {
    "changeFileList": "[\"{\\\"menuCommand\\\":\\\"ロード\\\",\\\"loadFile\\\":\\\"Load\\\"}\"]"
  }
}];
`)
	write(t, root, "img/menus/main/commands/load.avif", "x")

	rep, err := casefix.Fix(root)
	if err != nil {
		t.Fatal(err)
	}
	alias := filepath.Join(root, "img/menus/main/commands/Load.avif")
	if _, err := os.Stat(alias); err != nil {
		t.Fatalf("alias Load.avif no creado; aliases=%v err=%v", rep.Aliases, err)
	}
}

// Composición directa: loadBitmap('img/x/', "hero_" + n) con Hero_7.png.
func TestDirectComposeAlias(t *testing.T) {
	root := t.TempDir()
	write(t, root, "index.html", "<html></html>")
	write(t, root, "data/System.json", `{"gameTitle":"t"}`)
	write(t, root, "js/plugins/Basilisk.js", `
ImageManager.loadBitmap('img/pictures/', 'eyes_' + i, 0, true);
`)
	write(t, root, "img/pictures/Eyes_3.avif", "x")

	rep, err := casefix.Fix(root)
	if err != nil {
		t.Fatal(err)
	}
	alias := filepath.Join(root, "img/pictures/eyes_3.avif")
	if _, err := os.Stat(alias); err != nil {
		t.Fatalf("alias eyes_3.avif no creado; aliases=%v err=%v", rep.Aliases, err)
	}
}

// Sin conflicto: los nombres coinciden en caso → cero aliases.
func TestNoConflict(t *testing.T) {
	root := t.TempDir()
	write(t, root, "index.html", "<html></html>")
	write(t, root, "data/System.json", `{"gameTitle":"t"}`)
	write(t, root, "js/plugins.js", `ImageManager.loadBitmap('img/pictures/', 'Scene1');`)
	write(t, root, "img/pictures/Scene1.avif", "x")

	rep, err := casefix.Fix(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(rep.Aliases) != 0 {
		t.Errorf("esperaba 0 aliases, got %v", rep.Aliases)
	}
}
