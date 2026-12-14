package patches_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/reaver961025/mvforge/internal/fixture"
	"github.com/reaver961025/mvforge/pkg/patches"
)

func TestRegistryShape(t *testing.T) {
	seen := map[string]bool{}
	for _, p := range patches.Registry {
		if p.ID == "" || p.Version == "" || p.Name == "" || p.Description == "" {
			t.Errorf("parche incompleto: %+v", p)
		}
		if seen[p.ID] {
			t.Errorf("ID duplicado en el registro: %s", p.ID)
		}
		seen[p.ID] = true
	}
	if patches.Get("errlog") == nil || patches.Get("resolution") == nil || patches.Get("preload") == nil {
		t.Errorf("faltan parches esperados; IDs = %v", patches.IDs())
	}
	if patches.Get("noexiste") != nil {
		t.Errorf("Get(noexiste) debía devolver nil")
	}
}

func TestSelectDefaultsAndOptIn(t *testing.T) {
	// siempre-on (resolution, nwshim) + errlog con su switch legacy
	sel := patches.Select(true, nil)
	if len(sel) != 3 || ids(sel)[0] != "errlog" || ids(sel)[1] != "resolution" || ids(sel)[2] != "nwshim" {
		t.Fatalf("default = %v", ids(sel))
	}
	// resolution y nwshim son AlwaysOn: aplican sin opt-in ni errlog
	sel = patches.Select(false, nil)
	if len(sel) != 2 || ids(sel)[0] != "resolution" || ids(sel)[1] != "nwshim" {
		t.Fatalf("always-on = %v", ids(sel))
	}
	// opt-in de preload; los IDs desconocidos se ignoran
	sel = patches.Select(false, []string{"preload", "desconocido"})
	if got := ids(sel); len(got) != 3 || got[0] != "resolution" || got[1] != "nwshim" || got[2] != "preload" {
		t.Fatalf("opt-in = %v", got)
	}
	// errlog sigue activo si su switch legacy está on y también se lista
	sel = patches.Select(true, []string{"errlog"})
	if len(sel) != 3 || ids(sel)[0] != "errlog" || ids(sel)[1] != "resolution" || ids(sel)[2] != "nwshim" {
		t.Fatalf("combinado = %v", ids(sel))
	}
}

func ids(ps []*patches.Patch) []string {
	out := make([]string, 0, len(ps))
	for _, p := range ps {
		out = append(out, p.ID)
	}
	return out
}

func TestApplyResolutionAndPreload(t *testing.T) {
	m := fixture.New(t.TempDir())
	root := m.Root

	// resolution: plugin + registro en plugins.js
	changed, err := patches.Get("resolution").Apply(root)
	if err != nil || !changed {
		t.Fatalf("resolution apply: changed=%v err=%v", changed, err)
	}
	resSrc, err := os.ReadFile(filepath.Join(root, "js", "plugins", "MVForgeResolution.js"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(resSrc), "mvforge-resolution-style") {
		t.Errorf("el plugin de resolución no inyecta su estilo")
	}
	if !strings.Contains(string(resSrc), "_defaultStretchMode") {
		t.Errorf("el plugin de resolución no activa el modo stretch del motor")
	}
	if !patches.Get("resolution").AlwaysOn {
		t.Errorf("resolution debía ser AlwaysOn (paridad NW.js: sin el stretch el canvas se recorta)")
	}
	if patches.Get("errlog").AlwaysOn {
		t.Errorf("errlog debía seguir su switch legacy (DefaultOn), no AlwaysOn")
	}

	// preload: plugin + manifiesto de imágenes
	changed, err = patches.Get("preload").Apply(root)
	if err != nil || !changed {
		t.Fatalf("preload apply: changed=%v err=%v", changed, err)
	}
	manifestRaw, err := os.ReadFile(filepath.Join(root, "img", "mvforge_manifest.json"))
	if err != nil {
		t.Fatal(err)
	}
	manifest := string(manifestRaw)
	for _, want := range []string{`"system":["IconSet","Loading","Window"]`, `"characters":["Actor1"]`} {
		if !strings.Contains(manifest, want) {
			t.Errorf("manifiesto sin %s: %s", want, manifest)
		}
	}

	// ambos registrados en plugins.js, sin duplicados al reaplicar
	manifestJS, _ := os.ReadFile(filepath.Join(root, "js", "plugins.js"))
	for _, name := range []string{"MVForgeResolution", "MVForgePreloader"} {
		if !strings.Contains(string(manifestJS), name) {
			t.Errorf("plugins.js no registra %s", name)
		}
	}
	patches.Get("resolution").Apply(root)
	patches.Get("preload").Apply(root)
	manifestJS, _ = os.ReadFile(filepath.Join(root, "js", "plugins.js"))
	if got := strings.Count(string(manifestJS), "MVForgeResolution"); got != 1 {
		t.Errorf("MVForgeResolution registrado %d veces", got)
	}
	if got := strings.Count(string(manifestJS), "MVForgePreloader"); got != 1 {
		t.Errorf("MVForgePreloader registrado %d veces", got)
	}

	// el proyecto fuente queda intacto en contenido JS propio (plugins.js solo crece)
	if !strings.Contains(string(manifestJS), "SomePlugin") {
		t.Errorf("los plugins originales desaparecieron del manifiesto")
	}
}

func TestErrlogPatchDelegates(t *testing.T) {
	m := fixture.New(t.TempDir())
	changed, err := patches.Get("errlog").Apply(m.Root)
	if err != nil || !changed {
		t.Fatalf("errlog apply: changed=%v err=%v", changed, err)
	}
	manifestJS, _ := os.ReadFile(filepath.Join(m.Root, "js", "plugins.js"))
	if !strings.Contains(string(manifestJS), "MVForgeErrorLogger") {
		t.Errorf("plugins.js no registra el logger")
	}
	index, _ := os.ReadFile(filepath.Join(m.Root, "index.html"))
	if !strings.Contains(string(index), "mvforge-bootstrap") {
		t.Errorf("index.html sin el arranque temprano")
	}
	if patches.Get("preload").DefaultOn {
		t.Errorf("preload debía ser opt-in (DefaultOn=false)")
	}
	if !patches.Get("errlog").DefaultOn {
		t.Errorf("errlog debía ser DefaultOn=true (compatibilidad con [error_log])")
	}
}

// Regresión v0.13.0: nwshim v2 (capa Node/NW.js para cef) debe quedar en
// <head>, antes que cualquier script del juego, y ser idempotente.
func TestApplyNwshim(t *testing.T) {
	m := fixture.New(t.TempDir())
	root := m.Root

	changed, err := patches.Get("nwshim").Apply(root)
	if err != nil || !changed {
		t.Fatalf("nwshim apply: changed=%v err=%v", changed, err)
	}
	ib, err := os.ReadFile(filepath.Join(root, "index.html"))
	if err != nil {
		t.Fatal(err)
	}
	src := string(ib)
	if !strings.Contains(src, "mvforge-nwshim") {
		t.Fatal("el marcador mvforge-nwshim no está en index.html")
	}
	if !strings.Contains(src, "window.require") {
		t.Fatal("el shim debe definir window.require")
	}
	changed, err = patches.Get("nwshim").Apply(root)
	if err != nil || changed {
		t.Fatalf("nwshim 2ª pasada: changed=%v err=%v", changed, err)
	}
}
