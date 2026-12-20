// Test end-to-end del pipeline sobre un proyecto RPG Maker MZ (v0.15):
// detección de motor, conversión AVIF, reescritura con el patrón MZ
// (Utils.encodeURI), poda de effects/ y empaquetado portable.
package pipeline_test

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/reaver961025/mvforge/internal/fixture"
	"github.com/reaver961025/mvforge/pkg/config"
	"github.com/reaver961025/mvforge/pkg/engine"
	"github.com/reaver961025/mvforge/pkg/pipeline"
)

// TestPipelineMZProject corre el pipeline completo sobre el fixture MZ.
func TestPipelineMZProject(t *testing.T) {
	if testing.Short() {
		t.Skip("short mode")
	}
	m := fixture.NewMZ(t.TempDir())
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	// avifenc real vendored si existe; si no, un falso que copia entrada→salida
	if _, err := os.Stat(filepath.Join(root, "third_party", "avifenc", "linux-amd64", "avifenc")); err == nil {
		t.Setenv("MVFORGE_THIRD_PARTY", filepath.Join(root, "third_party"))
	} else {
		os.MkdirAll(filepath.Join(root, "third_party", "avifenc", "linux-amd64"), 0o755)
		os.WriteFile(filepath.Join(root, "third_party", "avifenc", "linux-amd64", "avifenc"),
			[]byte("#!/bin/bash\nn=$(( $# - 1 ))\nin=\"${!n}\"\nout=\"${!#}\"\ncp \"$in\" \"$out\"\n"), 0o755)
		t.Setenv("MVFORGE_THIRD_PARTY", filepath.Join(root, "third_party"))
	}

	var events []pipeline.Event
	cfg := config.Default()

	res, err := pipeline.Run(context.Background(), pipeline.Options{
		ProjectPath: m.Root,
		Cfg:         cfg,
		Platform:    "linux",
		Formats:     []string{"portable"},
		OutputDir:   t.TempDir(),
		WorkDir:     t.TempDir(),
		Report:      func(e pipeline.Event) { events = append(events, e) },
	})
	if err != nil {
		t.Fatalf("pipeline.Run(MZ): %v", err)
	}

	// 1) motor detectado: MZ
	if res.Project.Engine != engine.MZ {
		t.Fatalf("Engine = %q, want mz", res.Project.Engine)
	}
	if res.Project.Title != "MZ Quest" || res.Project.Width != 1280 || res.Project.Height != 720 {
		t.Errorf("meta MZ = %+v", res.Project)
	}

	// 2) conversión AVIF: 5 imágenes del fixture MZ
	if res.Avif == nil || res.Avif.Converted != 5 {
		t.Fatalf("Avif = %+v", res.Avif)
	}

	// 3) rewrite con el patrón MZ: rmmz_managers.js parcheado a .avif
	if res.Rewrite == nil || res.Rewrite.FilesChanged == 0 {
		t.Fatalf("Rewrite = %+v", res.Rewrite)
	}
	staged := res.StagingDir
	b, _ := os.ReadFile(filepath.Join(staged, "js", "rmmz_managers.js"))
	if !strings.Contains(string(b), `Utils.encodeURI(filename) + ".avif"`) {
		t.Errorf("loader MZ sin parchear en staging:\n%s", string(b))
	}
	// el loader MV (encodeURIComponent) no existe en MZ: nada que comprobar

	// 4) poda: el efecto sin referencia eliminado del staging; el proyecto
	// fuente intacto
	if _, err := os.Stat(filepath.Join(staged, "effects", "MZUnusedEffect.efkefc")); !os.IsNotExist(err) {
		t.Error("MZUnusedEffect.efkefc no eliminado del staging")
	}
	if _, err := os.Stat(filepath.Join(m.Root, "effects", "MZUnusedEffect.efkefc")); err != nil {
		t.Error("¡el proyecto fuente fue modificado!")
	}
	// el audio sin referencia también se poda en MZ
	if _, err := os.Stat(filepath.Join(staged, "audio", "bgm", "MZUnused.ogg")); !os.IsNotExist(err) {
		t.Error("MZUnused.ogg no eliminado del staging")
	}

	// 5) errlog inyectado (el manifiesto js/plugins.js de MZ tiene el mismo
	// formato var $plugins)
	if !res.ErrLog {
		t.Fatal("errlog no inyectado en MZ")
	}

	// 6) artefacto portable emitido
	var seven string
	for _, a := range res.Artifacts {
		if a.Kind == "portable7z" {
			seven = a.Path
		}
	}
	if seven == "" {
		t.Fatalf("sin portable7z: %+v", res.Artifacts)
	}
	if st, err := os.Stat(seven); err != nil || st.Size() < 200 {
		t.Errorf("7z inválido: %v", err)
	}

	// 7) eventos de progreso de todos los pasos
	steps := map[string]bool{}
	for _, e := range events {
		steps[e.Step] = true
	}
	for _, s := range []string{"detect", "convert", "rewrite", "prune", "patch", "package", "done"} {
		if !steps[s] {
			t.Errorf("sin evento de paso %q", s)
		}
	}
}

// TestPipelineMZAudioFormat: la transcodificación a mp3 parchea el
// audioFileExt de MZ (return ".ogg" → ".mp3") y la purga usa solo .ogg.
func TestPipelineMZAudioFormat(t *testing.T) {
	if testing.Short() {
		t.Skip("short mode")
	}
	m := fixture.NewMZ(t.TempDir())
	root, _ := filepath.Abs("../..")
	if _, err := os.Stat(filepath.Join(root, "third_party", "avifenc", "linux-amd64", "avifenc")); err == nil {
		t.Setenv("MVFORGE_THIRD_PARTY", filepath.Join(root, "third_party"))
	} else {
		os.MkdirAll(filepath.Join(root, "third_party", "avifenc", "linux-amd64"), 0o755)
		os.WriteFile(filepath.Join(root, "third_party", "avifenc", "linux-amd64", "avifenc"),
			[]byte("#!/bin/bash\nn=$(( $# - 1 ))\nin=\"${!n}\"\nout=\"${!#}\"\ncp \"$in\" \"$out\"\n"), 0o755)
		t.Setenv("MVFORGE_THIRD_PARTY", filepath.Join(root, "third_party"))
	}

	cfg := config.Default()
	cfg.Audio.Format = "mp3"
	// sin codificador en el sandbox de CI: el paso degrada a aviso; el
	// parche de audioFileExt se aplica igual (RewriteAudio corre siempre
	// que format != "")
	res, err := pipeline.Run(context.Background(), pipeline.Options{
		ProjectPath: m.Root,
		Cfg:         cfg,
		Platform:    "linux",
		Formats:     []string{"portable"},
		OutputDir:   t.TempDir(),
		WorkDir:     t.TempDir(),
	})
	if err != nil {
		t.Fatalf("Run(MZ mp3): %v", err)
	}
	b, err := os.ReadFile(filepath.Join(res.StagingDir, "js", "rmmz_managers.js"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), `return ".mp3"`) {
		t.Errorf("audioFileExt MZ no parcheado a .mp3:\n%s", string(b))
	}
}
