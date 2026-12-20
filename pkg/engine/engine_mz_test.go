// Tests del soporte RPG Maker MZ (v0.15): detección de motor, patrones del
// loader (Utils.encodeURI), audioFileExt MZ y carpetas exclusivas
// (effects/, fonts/, movies/) en detección, reescritura y auditoría.
package engine_test

import (
	"os"
	"path/filepath"
	"regexp"
	"testing"

	"github.com/reaver961025/mvforge/internal/fixture"
	"github.com/reaver961025/mvforge/pkg/engine"
)

func TestDetectMZ(t *testing.T) {
	m := fixture.NewMZ(t.TempDir())
	p, err := engine.Detect(m.Root)
	if err != nil {
		t.Fatalf("Detect: %v", err)
	}
	if p.Engine != engine.MZ {
		t.Errorf("Engine = %q, want mz", p.Engine)
	}
	if p.EngineName != "RPG Maker MZ" {
		t.Errorf("EngineName = %q", p.EngineName)
	}
	// metadatos desde data/System.json (MZ no usa package.json)
	if p.Title != "MZ Quest" {
		t.Errorf("Title = %q, want MZ Quest (desde System.json gameTitle)", p.Title)
	}
	if p.Width != 1280 || p.Height != 720 {
		t.Errorf("tamaño = %dx%d, want 1280x720 (advanced.screen*)", p.Width, p.Height)
	}
	spec := p.Spec()
	if spec == nil || spec.ID != engine.MZ {
		t.Fatalf("Spec() = %+v", spec)
	}
	// carpetas exclusivas de MZ declaradas
	for _, d := range []string{"effects", "fonts", "movies"} {
		found := false
		for _, a := range spec.AssetDirs {
			if a == d {
				found = true
			}
		}
		if !found {
			t.Errorf("AssetDirs de MZ no contiene %q: %v", d, spec.AssetDirs)
		}
	}
	// MZ solo pide .ogg
	if len(spec.AudioExts) != 1 || spec.AudioExts[0] != ".ogg" {
		t.Errorf("AudioExts = %v, want [.ogg] (MZ no tiene fallback m4a)", spec.AudioExts)
	}
	// opus no es recomendado en MZ (vorbisdecoder WASM solo entiende vorbis)
	for _, f := range spec.RecommendedAudioFormats {
		if f == "opus" {
			t.Errorf("opus no debe ser formato recomendado de MZ: %v", spec.RecommendedAudioFormats)
		}
	}
}

func TestDetectMVStillWorks(t *testing.T) {
	m := fixture.New(t.TempDir())
	p, err := engine.Detect(m.Root)
	if err != nil {
		t.Fatalf("Detect: %v", err)
	}
	if p.Engine != engine.MV {
		t.Errorf("Engine = %q, want mv (el fixture MV no debe regresar como MZ)", p.Engine)
	}
	if p.Title != "Mini Quest" || p.Width != 816 {
		t.Errorf("meta MV roto: %q %dx%d", p.Title, p.Width, p.Height)
	}
}

// TestDetectMZInsideWww: un proyecto MZ empaquetado con todo bajo www/ (el
// layout NW.js) también se detecta.
func TestDetectMZInsideWww(t *testing.T) {
	dir := t.TempDir()
	inner := fixture.NewMZ(dir)
	outer := filepath.Join(dir, "packaged")
	must(t, os.MkdirAll(outer, 0o755))
	must(t, os.Rename(inner.Root, filepath.Join(outer, "www")))
	p, err := engine.Detect(outer)
	if err != nil {
		t.Fatalf("Detect(www anidado): %v", err)
	}
	if p.Engine != engine.MZ {
		t.Errorf("Engine = %q, want mz", p.Engine)
	}
}

// TestDetectRejectsGarbage: un directorio sin core de motor conocido se
// rechaza con ErrUnsupported.
func TestDetectRejectsGarbage(t *testing.T) {
	dir := t.TempDir()
	// index.html + js/main.js + data/ SIN core: MV y MZ comparten layout,
	// el discriminador es el archivo de core — esto no es ninguno.
	must(t, os.MkdirAll(filepath.Join(dir, "js"), 0o755))
	must(t, os.MkdirAll(filepath.Join(dir, "data"), 0o755))
	must(t, os.WriteFile(filepath.Join(dir, "index.html"), []byte("<html></html>"), 0o644))
	must(t, os.WriteFile(filepath.Join(dir, "js", "main.js"), []byte("x"), 0o644))
	if _, err := engine.Detect(dir); err == nil {
		t.Fatal("Detect aceptó un directorio sin core de motor")
	}
}

// TestMZLoaderPattern: la regex del Spec MZ matchea la construcción real
// del corescript (folder + Utils.encodeURI(filename) + ".png") y NO la de
// MV (encodeURIComponent), y viceversa.
func TestMZLoaderPattern(t *testing.T) {
	mzLine := `const url = folder + Utils.encodeURI(filename) + ".png";`
	mvLine := `var path = folder + encodeURIComponent(filename) + '.png';`

	mzSpec := engine.Get(engine.MZ)
	if mzSpec == nil {
		t.Fatal("Spec MZ no registrado")
	}
	mzRe := regexp.MustCompile(mzSpec.ImageLoaderPattern)
	if !mzRe.MatchString(mzLine) {
		t.Error("la pattern MZ no matchea el loader MZ (Utils.encodeURI)")
	}
	if mzRe.MatchString(mvLine) {
		t.Error("la pattern MZ no debería matchear el loader MV")
	}

	mvSpec := engine.Get(engine.MV)
	if mvSpec == nil {
		t.Fatal("Spec MV no registrado")
	}
	mvRe := regexp.MustCompile(mvSpec.ImageLoaderPattern)
	if !mvRe.MatchString(mvLine) {
		t.Error("la pattern MV no matchea el loader MV (encodeURIComponent)")
	}
	if mvRe.MatchString(mzLine) {
		t.Error("la pattern MV no debería matchear el loader MZ")
	}
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}
