package pipeline_test

import (
	"archive/zip"
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/reaver961025/mvforge/internal/fixture"
	"github.com/reaver961025/mvforge/pkg/config"
	"github.com/reaver961025/mvforge/pkg/loc"
	"github.com/reaver961025/mvforge/pkg/pipeline"
)

// readZipString returns the content of one file inside a zip archive.
func readZipString(t *testing.T, path, name string) string {
	t.Helper()
	zr, err := zip.OpenReader(path)
	if err != nil {
		t.Fatal(err)
	}
	defer zr.Close()
	for _, f := range zr.File {
		if f.Name != name {
			continue
		}
		rc, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		defer rc.Close()
		b, err := io.ReadAll(rc)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	t.Fatalf("%s no está en %s", name, path)
	return ""
}

func TestPipelineLocVariant(t *testing.T) {
	setThirdParty(t)
	m := fixture.New(t.TempDir())

	csvPath := filepath.Join(t.TempDir(), "es.csv")
	catalog := []loc.Row{
		{ID: "System.json#/gameTitle", Orig: "Mini Quest", Tran: "Mini Aventura"},
		{ID: "Map001.json#/events/0/pages/0/list/1/parameters/0", Orig: "¡Hola, héroe!", Tran: "¡Hola!"},
	}
	if err := loc.WriteCatalog(csvPath, catalog); err != nil {
		t.Fatal(err)
	}

	run := func(variant, locFile string) *pipeline.Result {
		t.Helper()
		res, err := pipeline.Run(context.Background(), pipeline.Options{
			ProjectPath: m.Root,
			Cfg:         config.Default(),
			Platform:    "linux",
			Formats:     []string{"web"},
			OutputDir:   t.TempDir(),
			WorkDir:     t.TempDir(),
			LocFile:     locFile,
			Variant:     variant,
		})
		if err != nil {
			t.Fatalf("pipeline.Run(%q): %v", variant, err)
		}
		return res
	}

	// build base (sin traducción)
	base := run("", "")
	if len(base.Artifacts) != 1 || !strings.HasSuffix(base.Artifacts[0].Path, "Mini_Quest-web.zip") {
		t.Fatalf("artefactos base = %+v", base.Artifacts)
	}
	if base.Loc != nil {
		t.Errorf("la build base no debía aplicar loc")
	}
	if got := readZipString(t, base.Artifacts[0].Path, "data/System.json"); !strings.Contains(got, "Mini Quest") {
		t.Errorf("la build base no debe estar traducida")
	}

	// build variante es
	es := run("es", csvPath)
	if es.Loc == nil || es.Loc.Applied != 2 {
		t.Fatalf("loc = %+v", es.Loc)
	}
	if len(es.Artifacts) != 1 || !strings.HasSuffix(es.Artifacts[0].Path, "Mini_Quest-es-web.zip") {
		t.Fatalf("artefactos es = %+v", es.Artifacts)
	}
	if got := readZipString(t, es.Artifacts[0].Path, "data/System.json"); !strings.Contains(got, "Mini Aventura") {
		t.Errorf("la variante es no tradujo el título")
	}
	if got := readZipString(t, es.Artifacts[0].Path, "data/Map001.json"); !strings.Contains(got, "¡Hola!") {
		t.Errorf("la variante es no tradujo el diálogo")
	}

	// el proyecto original queda intacto
	sysRaw, _ := os.ReadFile(filepath.Join(m.Root, "data", "System.json"))
	if strings.Contains(string(sysRaw), "Mini Aventura") {
		t.Errorf("el proyecto fuente fue modificado")
	}
}
