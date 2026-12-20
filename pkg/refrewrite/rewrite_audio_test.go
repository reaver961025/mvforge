package refrewrite_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/reaver961025/mvforge/pkg/engine"
	"github.com/reaver961025/mvforge/pkg/refrewrite"
)

func writeAt(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func readAt(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// TestRewriteAudioEnginePatch: el motor MV elige '.ogg'/'.m4a' en runtime;
// con un formato final mp3 el audioFileExt debe devolver '.mp3'.
func TestRewriteAudioEnginePatch(t *testing.T) {
	root := t.TempDir()
	writeAt(t, filepath.Join(root, "js", "rpg_managers.js"), `
AudioManager.audioFileExt = function() {
    if (Utils.canPlayOgg()) {
        return '.ogg';
    } else {
        return '.m4a';
    }
};
AudioManager.createBuffer = function() { return null; };
`)
	writeAt(t, filepath.Join(root, "js", "main.js"), `window.onload = function() {};`)

	st, err := refrewrite.RewriteAudio(root, engine.Get(engine.MV), ".mp3")
	if err != nil {
		t.Fatal(err)
	}
	if len(st.EnginePatches) == 0 {
		t.Fatalf("debería reportar el parche de audioFileExt: %+v", st)
	}
	got := readAt(t, filepath.Join(root, "js", "rpg_managers.js"))
	if strings.Contains(got, "'.ogg'") || strings.Contains(got, "'.m4a'") {
		t.Errorf("los literales del audioFileExt no se reescribieron:\n%s", got)
	}
	// dentro del audioFileExt ambas ramas devuelven '.mp3'
	seg := got[strings.Index(got, "audioFileExt"):]
	if strings.Count(seg, "'.mp3'") != 2 {
		t.Errorf("ambas ramas deben devolver '.mp3':\n%s", seg)
	}
}

// TestRewriteAudioLiteralPass: "Name.ogg"/"Name.m4a" → "Name.mp3" cuando el
// nombre ya existe convertido (X.mp3 presente, origen ausente).
func TestRewriteAudioLiteralPass(t *testing.T) {
	root := t.TempDir()
	writeAt(t, filepath.Join(root, "audio", "bgm", "Theme1.mp3"), "converted")
	writeAt(t, filepath.Join(root, "js", "plugins", "P.js"), `
play("audio/bgm/Theme1.ogg");
play2("Theme1.m4a");
keep("Other.ogg");
`)
	writeAt(t, filepath.Join(root, "data", "Map001.json"), `{"bgm":{"name":"Theme1.ogg"}}`)

	st, err := refrewrite.RewriteAudio(root, engine.Get(engine.MV), ".mp3")
	if err != nil {
		t.Fatal(err)
	}
	if st.Replacements != 3 {
		t.Fatalf("3 literales deberían reescribirse (2 en JS + 1 en data), got %d", st.Replacements)
	}
	got := readAt(t, filepath.Join(root, "js", "plugins", "P.js"))
	if strings.Contains(got, "Theme1.ogg") || strings.Contains(got, "Theme1.m4a") {
		t.Errorf("literales de audio convertidos sin reescribir:\n%s", got)
	}
	if !strings.Contains(got, "Theme1.mp3") {
		t.Errorf("debería apuntar a Theme1.mp3:\n%s", got)
	}
	if !strings.Contains(got, `"Other.ogg"`) {
		t.Errorf("Other.ogg no tiene .mp3: su literal no se toca:\n%s", got)
	}
	if !strings.Contains(readAt(t, filepath.Join(root, "data", "Map001.json")), "Theme1.mp3") {
		t.Errorf("el literal de data también se reescribe")
	}
}

// TestRewriteAudioIdempotent: reescribir dos veces no duplica cambios.
func TestRewriteAudioIdempotent(t *testing.T) {
	root := t.TempDir()
	writeAt(t, filepath.Join(root, "audio", "se", "Cursor.mp3"), "converted")
	writeAt(t, filepath.Join(root, "js", "plugins", "P.js"), `play("Cursor.ogg");`)

	if _, err := refrewrite.RewriteAudio(root, engine.Get(engine.MV), ".mp3"); err != nil {
		t.Fatal(err)
	}
	first := readAt(t, filepath.Join(root, "js", "plugins", "P.js"))
	st, err := refrewrite.RewriteAudio(root, engine.Get(engine.MV), ".mp3")
	if err != nil {
		t.Fatal(err)
	}
	second := readAt(t, filepath.Join(root, "js", "plugins", "P.js"))
	if first != second {
		t.Errorf("no idempotente:\n%s\n---\n%s", first, second)
	}
	if st.Replacements != 0 {
		t.Errorf("segunda pasada no debería reemplazar nada: %d", st.Replacements)
	}
}
