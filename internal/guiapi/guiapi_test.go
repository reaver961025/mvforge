package guiapi_test

import (
	"bytes"
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/reaver961025/mvforge/internal/fixture"
	"github.com/reaver961025/mvforge/internal/guiapi"
	"github.com/reaver961025/mvforge/pkg/loc"
)

func postJSON(t *testing.T, ts *httptest.Server, path string, body any) (int, map[string]any) {
	t.Helper()
	b, _ := json.Marshal(body)
	req := httptest.NewRequest("POST", path, bytes.NewReader(b))
	rr := httptest.NewRecorder()
	ts.Config.Handler.ServeHTTP(rr, req)
	var out map[string]any
	_ = json.Unmarshal(rr.Body.Bytes(), &out)
	return rr.Code, out
}

func writeCatalog(t *testing.T, project string) string {
	t.Helper()
	rep, err := loc.Extract(loc.Options{ProjectDir: project})
	if err != nil {
		t.Fatal(err)
	}
	rows := rep.Rows
	n := 0
	for i := range rows {
		if rows[i].Orig != "" && n < 2 {
			rows[i].Tran = "TRADUCIDO " + rows[i].ID
			n++
		}
	}
	if n == 0 {
		t.Fatalf("el fixture no produjo textos traducibles")
	}
	path := filepath.Join(t.TempDir(), "catalogo.csv")
	if err := loc.WriteCatalog(path, rows); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestHandleLocDryRunAndApply(t *testing.T) {
	m := fixture.New(t.TempDir())
	csv := writeCatalog(t, m.Root)
	srv := guiapi.New()
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	// dry-run: informe sin escribir
	dataBefore, _ := os.ReadFile(filepath.Join(m.Root, "data", "Actors.json"))
	code, out := postJSON(t, ts, "/api/loc", map[string]any{"project": m.Root, "csv": csv, "dry_run": true})
	if code != 200 {
		t.Fatalf("dry_run: HTTP %d: %v", code, out)
	}
	if out["applied"].(float64) != 2 {
		t.Errorf("dry_run aplicados = %v", out["applied"])
	}
	if out["target"] != m.Root {
		t.Errorf("dry_run target = %v", out["target"])
	}
	dataAfter, _ := os.ReadFile(filepath.Join(m.Root, "data", "Actors.json"))
	if !bytes.Equal(dataBefore, dataAfter) {
		t.Errorf("el dry-run escribió en el proyecto")
	}

	// apply real: copia a <project>-loc, original intacto
	code, out = postJSON(t, ts, "/api/loc", map[string]any{"project": m.Root, "csv": csv})
	if code != 200 {
		t.Fatalf("apply: HTTP %d: %v", code, out)
	}
	target := out["target"].(string)
	if target != m.Root+"-loc" {
		t.Errorf("target = %s", target)
	}
	copyData, err := os.ReadFile(filepath.Join(target, "data", "Actors.json"))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(copyData, []byte("TRADUCIDO")) {
		t.Errorf("la copia no contiene las traducciones")
	}
	origData, _ := os.ReadFile(filepath.Join(m.Root, "data", "Actors.json"))
	if bytes.Contains(origData, []byte("TRADUCIDO")) {
		t.Errorf("el proyecto original fue reescrito")
	}

	// errores esperables
	code, _ = postJSON(t, ts, "/api/loc", map[string]any{"project": m.Root})
	if code != 400 {
		t.Errorf("sin csv: HTTP %d", code)
	}
	code, _ = postJSON(t, ts, "/api/loc", map[string]any{"project": "/tmp/no-existe", "csv": csv})
	if code != 400 {
		t.Errorf("proyecto inexistente: HTTP %d", code)
	}
}

func TestCfgFromPatchesAndErrLog(t *testing.T) {
	tr := true
	fa := false
	in := guiapi.BuildIn{Patches: []string{"resolution", "preload"}, ErrLog: &fa, CoreDir: "/ruta/ace",
		RuntimeEngine: "cef", RuntimeCefDir: "/ruta/cef"}
	cfg := guiapi.CfgFrom(in)
	if len(cfg.Patches.Enabled) != 2 || cfg.ErrorLog.Enabled || cfg.Core.UpgradeDir != "/ruta/ace" {
		t.Errorf("cfg = %+v", cfg)
	}
	if cfg.Runtime.Engine != "cef" || cfg.Runtime.CefDir != "/ruta/cef" {
		t.Errorf("runtime cfg = %+v", cfg.Runtime)
	}
	cfg = guiapi.CfgFrom(guiapi.BuildIn{ErrLog: &tr})
	if !cfg.ErrorLog.Enabled || len(cfg.Patches.Enabled) != 0 {
		t.Errorf("default cfg = %+v", cfg)
	}
	cfg = guiapi.CfgFrom(guiapi.BuildIn{})
	if !cfg.ErrorLog.Enabled || cfg.Core.UpgradeDir != "" {
		t.Errorf("sin campos opcionales debe quedarse en los defaults (errlog=true, core vacío)")
	}
	// engine inválido se ignora y cae en el default wry
	cfg = guiapi.CfgFrom(guiapi.BuildIn{RuntimeEngine: "electron"})
	if cfg.Runtime.Engine != "wry" {
		t.Errorf("engine inválido = %q", cfg.Runtime.Engine)
	}
}

func TestHandleCheckCore(t *testing.T) {
	m := fixture.New(t.TempDir())
	srv := guiapi.New()
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()
	code, out := postJSON(t, ts, "/api/check", map[string]any{"path": m.Root})
	if code != 200 {
		t.Fatalf("check: HTTP %d", code)
	}
	core, ok := out["core"].(map[string]any)
	if !ok {
		t.Fatalf("check sin core: %v", out)
	}
	files, _ := core["core_files"].([]any)
	if len(files) != 2 {
		t.Errorf("core_files = %v", core["core_files"])
	}
	if core["updated"].(bool) {
		t.Errorf("el fixture no es un core actualizado")
	}
}
