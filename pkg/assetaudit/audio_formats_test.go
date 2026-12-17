package assetaudit_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/reaver961025/mvforge/internal/fixture"
	"github.com/reaver961025/mvforge/pkg/assetaudit"
)

// addAudio añade un fichero de audio al fixture con contenido cualquiera
// (la auditoría solo mira nombres, no contenidos).
func addAudio(t *testing.T, root, rel, marker string) {
	t.Helper()
	p := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte("fake-"+marker), 0o644); err != nil {
		t.Fatal(err)
	}
}

// TestAudioKeepExtsPrunesDeadFormats: el bug de v0.13 — RPG Maker referencia
// el audio por NOMBRE sin extensión y añade la extensión en runtime (.ogg en
// escritorio); los .m4a/.mp3/.wav referenciados por nombre son peso muerto,
// pero la auditoría clásica los conservaba porque el nombre base sí estaba
// referenciado.
func TestAudioKeepExtsPrunesDeadFormats(t *testing.T) {
	m := fixture.New(t.TempDir())
	addAudio(t, m.Root, "audio/bgm/Theme1.m4a", "m4a")
	addAudio(t, m.Root, "audio/bgm/Theme1.mp3", "mp3")
	addAudio(t, m.Root, "audio/se/Darkness6.mp3", "mp3")
	// Darkness6 referenciado por nombre (sin .ogg: quedará en silencio)
	if err := os.WriteFile(filepath.Join(m.Root, "js", "plugins", "Darkness.js"), []byte(`
AudioManager.playSe({name: "Darkness6", volume: 90, pitch: 100, pan: 0});
`), 0o644); err != nil {
		t.Fatal(err)
	}

	rep, err := assetaudit.Audit(m.Root, assetaudit.Options{
		KeepSystemImg: true,
		AudioKeepExts: []string{".ogg"},
	})
	if err != nil {
		t.Fatalf("Audit: %v", err)
	}

	inCandidates := func(n string) bool {
		for _, c := range rep.Candidates {
			if strings.HasSuffix(c, n) {
				return true
			}
		}
		return false
	}
	for _, dead := range []string{"Theme1.m4a", "Theme1.mp3", "Darkness6.mp3"} {
		if !inCandidates(dead) {
			t.Errorf("formato muerto %s debería ser candidato; got %v", dead, rep.Candidates)
		}
	}
	for _, keep := range []string{"Theme1.ogg", "Cursor.ogg"} {
		if inCandidates(keep) {
			t.Errorf("audio .ogg referenciado no debería ser candidato: %s", keep)
		}
	}
	// reporte separado de audio muerto
	if len(rep.AudioDead) != 3 {
		t.Fatalf("AudioDead debería listar Theme1.m4a/Theme1.mp3/Darkness6.mp3, got %v", rep.AudioDead)
	}
	// y el resumen lo menciona
	if !strings.Contains(rep.Summary(), "formato que el motor no carga") {
		t.Errorf("Summary debería mencionar el audio muerto: %s", rep.Summary())
	}
}

// TestAudioKeepExtsExplicitExtRefKept: un plugin que pide el fichero CON su
// extensión ("Blip.wav") lo conserva aunque la extensión no esté en la lista.
func TestAudioKeepExtsExplicitExtRefKept(t *testing.T) {
	m := fixture.New(t.TempDir())
	addAudio(t, m.Root, "audio/se/Blip.wav", "wav")
	if err := os.WriteFile(filepath.Join(m.Root, "js", "plugins", "Blip.js"), []byte(`
Blip.play = function() { WebAudioPlay("audio/se/Blip.wav"); };
`), 0o644); err != nil {
		t.Fatal(err)
	}
	rep, err := assetaudit.Audit(m.Root, assetaudit.Options{
		KeepSystemImg: true,
		AudioKeepExts: []string{".ogg"},
	})
	if err != nil {
		t.Fatalf("Audit: %v", err)
	}
	for _, c := range rep.Candidates {
		if strings.HasSuffix(c, "Blip.wav") {
			t.Errorf("referencia con extensión explícita (Blip.wav) debería conservarse; candidates=%v", rep.Candidates)
		}
	}
}

// TestAudioKeepExtsOffKeepsDeadFormats: sin AudioKeepExts la auditoría se
// comporta como en v0.13 (todo lo referenciado por nombre sobrevive).
func TestAudioKeepExtsOffKeepsDeadFormats(t *testing.T) {
	m := fixture.New(t.TempDir())
	addAudio(t, m.Root, "audio/bgm/Theme1.m4a", "m4a")
	addAudio(t, m.Root, "audio/bgm/Theme1.mp3", "mp3")
	rep, err := assetaudit.Audit(m.Root, assetaudit.Options{KeepSystemImg: true})
	if err != nil {
		t.Fatalf("Audit: %v", err)
	}
	for _, c := range rep.Candidates {
		if strings.Contains(c, "Theme1") {
			t.Errorf("sin AudioKeepExts el audio referenciado se conserva (v0.13): %s", c)
		}
	}
}

// TestPruneRemovesAudioDeadFormats: los candidatos de formato muerto se
// borran igual que el resto (Prune no distingue).
func TestPruneRemovesAudioDeadFormats(t *testing.T) {
	m := fixture.New(t.TempDir())
	addAudio(t, m.Root, "audio/bgm/Theme1.m4a", "m4a")
	rep, err := assetaudit.Audit(m.Root, assetaudit.Options{
		KeepSystemImg: true,
		AudioKeepExts: []string{".ogg"},
	})
	if err != nil {
		t.Fatalf("Audit: %v", err)
	}
	if _, err := assetaudit.Prune(m.Root, rep); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(m.Root, "audio", "bgm", "Theme1.m4a")); !os.IsNotExist(err) {
		t.Errorf("Theme1.m4a debería estar borrado tras Prune: %v", err)
	}
	if _, err := os.Stat(filepath.Join(m.Root, "audio", "bgm", "Theme1.ogg")); err != nil {
		t.Errorf("Theme1.ogg (el que el motor pide) debe seguir: %v", err)
	}
}
