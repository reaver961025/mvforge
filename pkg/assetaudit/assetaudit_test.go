package assetaudit_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/reaver961025/mvforge/internal/fixture"
	"github.com/reaver961025/mvforge/pkg/assetaudit"
)

func auditMini(t *testing.T, o assetaudit.Options) (*assetaudit.Report, string) {
	t.Helper()
	m := fixture.New(t.TempDir())
	rep, err := assetaudit.Audit(m.Root, o)
	if err != nil {
		t.Fatalf("Audit: %v", err)
	}
	return rep, m.Root
}

func TestUnusedAudioDetected(t *testing.T) {
	rep, _ := auditMini(t, assetaudit.Options{KeepSystemImg: true})
	// Theme1 (System.json + Map001) y Cursor (System.json) referenciados;
	// Unused.ogg no aparece en ningún lado.
	found := false
	for _, c := range rep.Candidates {
		if strings.HasSuffix(c, "audio/bgm/Unused.ogg") {
			found = true
		}
	}
	if !found {
		t.Fatalf("Unused.ogg no detectado; candidates=%v", rep.Candidates)
	}
	for _, c := range rep.Candidates {
		if strings.Contains(c, "Theme1") || strings.Contains(c, "Cursor") {
			t.Errorf("audio referenciado marcado como candidato: %s", c)
		}
	}
}

func TestReferencedImagesKept(t *testing.T) {
	rep, _ := auditMini(t, assetaudit.Options{KeepSystemImg: true})
	// Event2 (Map001 + plugins.js), Scene1 no referenciado → candidato
	for _, c := range rep.Candidates {
		if strings.Contains(c, "Event2") {
			t.Errorf("Event2 referenciado marcado como candidato: %s", c)
		}
	}
	hasScene1 := false
	for _, c := range rep.Candidates {
		if strings.Contains(c, "Scene1") {
			hasScene1 = true
		}
	}
	if !hasScene1 {
		t.Errorf("Scene1.png (no referenciado) debería ser candidato; got %v", rep.Candidates)
	}
}

func TestKeepSystemImgRule(t *testing.T) {
	rep, _ := auditMini(t, assetaudit.Options{KeepSystemImg: true})
	for _, c := range rep.Candidates {
		if strings.HasPrefix(c, "img/system/") {
			t.Errorf("img/system no se respeta: %s", c)
		}
	}
	// sin la regla, IconSet.png (no referenciado por nombre en data ni js) cae
	rep2, _ := auditMini(t, assetaudit.Options{KeepSystemImg: false})
	iconset := false
	for _, c := range rep2.Candidates {
		if strings.HasSuffix(c, "img/system/IconSet.png") {
			iconset = true
		}
	}
	if !iconset {
		t.Errorf("sin regla, IconSet.png debería ser candidato; got %v", rep2.Candidates)
	}
}

func TestKeepGlobs(t *testing.T) {
	rep, _ := auditMini(t, assetaudit.Options{KeepSystemImg: true, KeepGlobs: []string{"img/pictures/**"}})
	for _, c := range rep.Candidates {
		if strings.HasPrefix(c, "img/pictures/") {
			t.Errorf("KeepGlobs pictures no respetado: %s", c)
		}
	}
}

func TestPruneRemovesCandidates(t *testing.T) {
	rep, root := auditMini(t, assetaudit.Options{KeepSystemImg: true})
	n, err := assetaudit.Prune(root, rep)
	if err != nil {
		t.Fatal(err)
	}
	if n == 0 {
		t.Fatal("no se borró nada")
	}
	for _, c := range rep.Candidates {
		if _, err := os.Stat(filepath.Join(root, filepath.FromSlash(c))); !os.IsNotExist(err) {
			t.Errorf("sigue existiendo: %s", c)
		}
	}
	// el audio referenciado sigue
	for _, keep := range []string{"audio/bgm/Theme1.ogg", "audio/se/Cursor.ogg", "img/pictures/Event2.png"} {
		if _, err := os.Stat(filepath.Join(root, keep)); err != nil {
			t.Errorf("borrado indebido: %s (%v)", keep, err)
		}
	}
	// no quedan directorios vacíos nuevos en audio
	if _, err := os.Stat(filepath.Join(root, "audio", "se")); err == nil {
		// Cursor vive ahí: OK
	} else {
		t.Error("audio/se no debería desaparecer (Cursor.ogg vive ahí)")
	}
}

func TestCaseInsensitiveReference(t *testing.T) {
	m := fixture.New(t.TempDir())
	// referenciar Scene1 con mayúsculas distintas en un plugin
	p := filepath.Join(m.Root, "js", "plugins", "SomePlugin.js")
	os.WriteFile(p, []byte(`show("scene1");`), 0o644)
	rep, err := assetaudit.Audit(m.Root, assetaudit.Options{KeepSystemImg: true})
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range rep.Candidates {
		if strings.Contains(c, "Scene1") {
			t.Errorf("referencia case-insensitive no detectada: %s", c)
		}
	}
}

// Regresión: la alternación de RE2 es leftmost-first y un nombre corto
// ordenado antes que uno largo se tragaba la ocurrencia del largo
// ("battle" comiéndose "battle1") y el asset largo se podaba pese a estar
// referenciado (Battle1 en System.json de un proyecto real). Lo largo debe
// ganar en cada posición; la recursión corta sigue siendo candidata.
func TestShortNameMustNotSwallowLongerReference(t *testing.T) {
	m := fixture.New(t.TempDir())
	for _, name := range []string{"battle", "battle1"} {
		p := filepath.Join(m.Root, "audio", "bgm", name+".ogg")
		if err := os.WriteFile(p, []byte("ogg"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	// solo battle1 está referenciado (battle nunca aparece en el corpus)
	p := filepath.Join(m.Root, "js", "plugins", "SomePlugin.js")
	if err := os.WriteFile(p, []byte(`AudioManager.playBgm({name:"Battle1"});`), 0o644); err != nil {
		t.Fatal(err)
	}
	rep, err := assetaudit.Audit(m.Root, assetaudit.Options{KeepSystemImg: true})
	if err != nil {
		t.Fatal(err)
	}
	// battle1 debe conservarse; battle puede salir como candidato, pero el
	// modelo de seguridad substring-based también lo da por usado si su
	// nombre aparece dentro de otro ("battle" ⊂ "battle1"): ambos casos son
	// válidos, lo que NO puede pasar es podar battle1.
	for _, c := range rep.Candidates {
		if strings.HasSuffix(c, "audio/bgm/battle1.ogg") {
			t.Error("battle1.ogg podado pese a estar referenciado (swallow de alternación)")
		}
	}
}
