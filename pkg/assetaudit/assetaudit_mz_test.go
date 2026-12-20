// Tests de la auditoría/poda sobre un proyecto MZ: effects/, fonts/ y
// movies/ se escanean como assets del motor, y los efectos referenciados
// sobreviven mientras que los no referenciados son candidatos.
package assetaudit_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/reaver961025/mvforge/internal/fixture"
	"github.com/reaver961025/mvforge/pkg/assetaudit"
	"github.com/reaver961025/mvforge/pkg/engine"
)

func TestAuditMZ(t *testing.T) {
	m := fixture.NewMZ(t.TempDir())
	spec := engine.Get(engine.MZ)

	// el Map001.json referencia al efecto "Fire" (parámetro de evento);
	// hay que añadirlo porque el fixture base no lo trae.
	effCmd := `{"code": 343, "parameters": ["Fire"]}`
	mapPath := filepath.Join(m.Root, "data", "Map001.json")
	b, err := os.ReadFile(mapPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(mapPath, []byte(strings.Replace(string(b), `{"code": 0, "parameters": []}`, effCmd+`, {"code": 0, "parameters": []}`, 1)), 0o644); err != nil {
		t.Fatal(err)
	}

	rep, err := assetaudit.Audit(m.Root, assetaudit.Options{
		Engine:        spec,
		KeepSystemImg: true,
	})
	if err != nil {
		t.Fatal(err)
	}

	has := func(rel string) bool {
		for _, c := range rep.Candidates {
			if c == rel {
				return true
			}
		}
		return false
	}

	// efecto referenciado: conservado
	if has("effects/Fire.efkefc") {
		t.Error("Fire.efkefc está referenciado y aparece como candidato")
	}
	// efecto sin referencia: candidato (el RTP de MZ trae cientos)
	if !has("effects/MZUnusedEffect.efkefc") {
		t.Errorf("MZUnusedEffect.efkefc debería ser candidato; candidatos: %v", rep.Candidates)
	}
	// la película y la fuente se escanean (no referenciadas en el corpus →
	// candidatas; el pipeline MZ real las conserva vía keep o al estar
	// referenciadas por System.json/plugins)
	if rep.Scanned == 0 {
		t.Error("no se escaneó nada")
	}
}

// TestAuditMZAudioDead: audio referenciado en formato que MZ jamás pide
// (.m4a: audioFileExt de MZ siempre devuelve .ogg) es candidato muerto.
func TestAuditMZAudioDead(t *testing.T) {
	m := fixture.NewMZ(t.TempDir())
	// duplicado en formato muerto: Theme1.m4a junto al Theme1.ogg
	if err := os.WriteFile(filepath.Join(m.Root, "audio", "bgm", "Theme1.m4a"), oggBytes("Theme1-m4a"), 0o644); err != nil {
		t.Fatal(err)
	}
	rep, err := assetaudit.Audit(m.Root, assetaudit.Options{
		Engine:        engine.Get(engine.MZ),
		KeepSystemImg: true,
		AudioKeepExts: []string{".ogg"}, // MZ: solo .ogg
	})
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, d := range rep.AudioDead {
		if d == "audio/bgm/Theme1.m4a" {
			found = true
		}
	}
	if !found {
		t.Errorf("Theme1.m4a debería ser audio muerto en MZ; AudioDead=%v", rep.AudioDead)
	}
}

// TestPruneMZEffects: la poda elimina candidatos de effects/ y limpia los
// directorios vacíos del Spec MZ.
func TestPruneMZEffects(t *testing.T) {
	m := fixture.NewMZ(t.TempDir())
	spec := engine.Get(engine.MZ)
	rep, err := assetaudit.Audit(m.Root, assetaudit.Options{Engine: spec, KeepSystemImg: true})
	if err != nil {
		t.Fatal(err)
	}
	n, err := assetaudit.Prune(m.Root, rep, spec.AssetDirs...)
	if err != nil {
		t.Fatal(err)
	}
	if n == 0 {
		t.Fatal("la poda MZ no eliminó nada")
	}
	if _, err := os.Stat(filepath.Join(m.Root, "effects", "MZUnusedEffect.efkefc")); !os.IsNotExist(err) {
		t.Error("el efecto sin referencia sigue presente tras la poda")
	}
}

func oggBytes(name string) []byte {
	b := make([]byte, 64)
	copy(b, "OggS")
	copy(b[28:], "mz-test:"+name)
	return b
}
