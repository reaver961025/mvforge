package pipeline_test

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/reaver961025/mvforge/internal/fixture"
	"github.com/reaver961025/mvforge/pkg/config"
	"github.com/reaver961025/mvforge/pkg/errlog"
	"github.com/reaver961025/mvforge/pkg/pipeline"
)

// fakeAvifencDir crea un avifenc falso (script sh) que copia entrada→salida.
func fakeAvifencDir(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	script := `#!/bin/bash
n=$(( $# - 1 ))
in="${!n}"
out="${!#}"
cp "$in" "$out"
`
	if err := os.WriteFile(filepath.Join(dir, "avifenc"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return dir
}

// TestPipelineMiniProject corre el pipeline completo (con avifenc falso y sin
// runtime taurin) sobre el proyecto de prueba y verifica cada etapa.
func TestPipelineMiniProject(t *testing.T) {
	if testing.Short() {
		t.Skip("short mode")
	}
	m := fixture.New(t.TempDir())
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	// usar el avifenc real vendored (rápido en imágenes diminutas) o falso si no existe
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
	cfg.Prune.Keep = []string{} // dejar que Scene1.png sea candidato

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
		t.Fatalf("pipeline.Run: %v", err)
	}

	// conversion con el falso: 7 imágenes convertidas
	if res.Avif == nil || res.Avif.Converted != 7 {
		t.Fatalf("Avif = %+v", res.Avif)
	}
	// calidad por carpeta
	if res.Avif.Quality["pictures"] != 75 || res.Avif.Quality["system"] != 100 {
		t.Errorf("quality map = %v", res.Avif.Quality)
	}

	// rewrite aplicado
	if res.Rewrite == nil || res.Rewrite.FilesChanged == 0 {
		t.Fatalf("Rewrite = %+v", res.Rewrite)
	}
	staged := res.StagingDir
	b, _ := os.ReadFile(filepath.Join(staged, "js", "rpg_managers.js"))
	if !strings.Contains(string(b), ".avif'") {
		t.Error("loader no reescrito en staging")
	}

	// prune: Unused.ogg eliminado del staging (presente en el original)
	if _, err := os.Stat(filepath.Join(staged, "audio", "bgm", "Unused.ogg")); !os.IsNotExist(err) {
		t.Error("Unused.ogg no eliminado del staging")
	}
	if _, err := os.Stat(filepath.Join(m.Root, "audio", "bgm", "Unused.ogg")); err != nil {
		t.Error("¡el proyecto fuente fue modificado!")
	}

	// errlog inyectado
	if !res.ErrLog {
		t.Fatal("errlog no inyectado")
	}
	if _, err := os.Stat(filepath.Join(staged, "js", "plugins", errlog.PluginFile)); err != nil {
		t.Error("plugin logger no presente")
	}

	// artefacto portable
	if len(res.Artifacts) == 0 {
		t.Fatal("sin artefactos")
	}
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

	// eventos de progreso recibidos
	steps := map[string]bool{}
	for _, e := range events {
		steps[e.Step] = true
	}
	for _, s := range []string{"detect", "convert", "rewrite", "prune", "errlog", "package", "done"} {
		if !steps[s] {
			t.Errorf("sin evento de paso %q", s)
		}
	}
}

// TestPipelineWithFakeAvifenc usa MVFORGE_THIRD_PARTY para el binario falso.
func TestPipelineWithFakeAvifenc(t *testing.T) {
	dir := t.TempDir()
	os.MkdirAll(filepath.Join(dir, "avifenc", "linux-amd64"), 0o755)
	script := `#!/bin/bash
n=$(( $# - 1 ))
in="${!n}"
out="${!#}"
cp "$in" "$out"
`
	os.WriteFile(filepath.Join(dir, "avifenc", "linux-amd64", "avifenc"), []byte(script), 0o755)
	os.MkdirAll(filepath.Join(dir, "7zz"), 0o755)
	if root, err := filepath.Abs("../.."); err == nil {
		if real7 := filepath.Join(root, "third_party", "7zz", "7zz"); fileExists(real7) {
			os.Symlink(real7, filepath.Join(dir, "7zz", "7zz"))
		}
	}
	t.Setenv("MVFORGE_THIRD_PARTY", dir)
	_ = fakeAvifencDir(t) // keep helper referenced

	m := fixture.New(t.TempDir())
	res, err := pipeline.Run(context.Background(), pipeline.Options{
		ProjectPath: m.Root,
		Cfg:         config.Default(),
		Platform:    "linux",
		Formats:     []string{"portable"},
		OutputDir:   t.TempDir(),
		WorkDir:     t.TempDir(),
	})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if res.Avif == nil || res.Avif.Converted != 7 {
		t.Fatalf("Avif = %+v", res.Avif)
	}
}

func fileExists(p string) bool {
	st, err := os.Stat(p)
	return err == nil && st.Mode().IsRegular()
}
