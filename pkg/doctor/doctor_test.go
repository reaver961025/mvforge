package doctor_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/reaver961025/mvforge/internal/fixture"
	"github.com/reaver961025/mvforge/pkg/config"
	"github.com/reaver961025/mvforge/pkg/doctor"
)

func TestDoctorMiniFixture(t *testing.T) {
	m := fixture.New(t.TempDir())
	cfg := config.Default()
	rep, err := doctor.Run(m.Root, doctor.Options{
		Platform:      "linux",
		KeepSystemImg: cfg.Prune.KeepSystemImg,
		KeepGlobs:     cfg.Prune.Keep,
	})
	if err != nil {
		t.Fatalf("doctor.Run: %v", err)
	}

	// núcleo: el fixture solo define 4 de los 8 archivos → faltan los demás
	if _, ok := rep.Engine.Present["js/main.js"]; !ok {
		t.Errorf("js/main.js debería estar presente")
	}
	if _, ok := rep.Engine.Present["js/rpg_core.js"]; !ok {
		t.Errorf("js/rpg_core.js debería estar presente")
	}
	if len(rep.Engine.Missing) == 0 {
		t.Errorf("el fixture no define rpg_objects/scenes/sprites/windows: se esperaban faltantes")
	}
	for _, miss := range rep.Engine.Missing {
		if !strings.HasSuffix(miss, ".js") {
			t.Errorf("faltante con formato inesperado: %q", miss)
		}
	}

	// plugins: SomePlugin y Community_Basic existen en js/plugins/
	if len(rep.Plugins) != 2 {
		t.Errorf("plugins esperados 2, got %v", rep.Plugins)
	}
	if len(rep.MissingPlugins) != 0 {
		t.Errorf("no debería haber plugins sin archivo, got %v", rep.MissingPlugins)
	}

	// referencias rotas: People1 (faceName + código 101) no existe en img/faces
	if len(rep.BrokenRefs) != 2 {
		t.Errorf("se esperaban 2 referencias rotas (People1), got %v", rep.BrokenRefs)
	}
	people := 0
	for _, b := range rep.BrokenRefs {
		if strings.Contains(b, `"People1"`) {
			people++
		}
	}
	if people != 2 {
		t.Errorf("las referencias rotas deben señalar People1, got %v", rep.BrokenRefs)
	}

	// auditoría: Unused.ogg sin referencias es candidato
	foundUnused := false
	for _, c := range rep.Audit.Candidates {
		if strings.Contains(c, "Unused.ogg") {
			foundUnused = true
		}
	}
	if !foundUnused {
		t.Errorf("Unused.ogg debería ser candidato a poda: %v", rep.Audit.Candidates)
	}

	// veredicto: con referencias rotas debe ser "problemas"
	if rep.Verdict() != "problemas" {
		t.Errorf("veredicto esperado 'problemas', got %q", rep.Verdict())
	}
}

func TestDoctorVerdictOk(t *testing.T) {
	m := fixture.New(t.TempDir())
	// corregir el fixture antes de diagnosticar: crear la cara que falta y
	// los 4 archivos del núcleo ausentes (doctor los trata como problema)
	faces := filepath.Join(m.Root, "img", "faces")
	if err := os.MkdirAll(faces, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(faces, "People1.png"), []byte("png"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{"rpg_objects.js", "rpg_scenes.js", "rpg_sprites.js", "rpg_windows.js"} {
		if err := os.WriteFile(filepath.Join(m.Root, "js", f), []byte("// stub\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	cfg := config.Default()
	rep, err := doctor.Run(m.Root, doctor.Options{
		Platform:      "linux",
		KeepSystemImg: cfg.Prune.KeepSystemImg,
		KeepGlobs:     cfg.Prune.Keep,
	})
	if err != nil {
		t.Fatalf("doctor.Run: %v", err)
	}
	if len(rep.BrokenRefs) != 0 {
		t.Errorf("con la cara creada no debe haber rotas, got %v", rep.BrokenRefs)
	}
	if rep.Verdict() != "avisos" {
		// Unused.ogg sigue sin referencias → aviso de poda
		t.Errorf("veredicto esperado 'avisos', got %q", rep.Verdict())
	}
}
