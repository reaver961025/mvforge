package loc_test

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/reaver961025/mvforge/internal/fixture"
	"github.com/reaver961025/mvforge/pkg/loc"
)

// rowByID indexes a report's rows by id.
func rowByID(rep *loc.Report, id string) (loc.Row, bool) {
	for _, r := range rep.Rows {
		if r.ID == id {
			return r, true
		}
	}
	return loc.Row{}, false
}

func origOf(t *testing.T, rep *loc.Report, id string) string {
	t.Helper()
	r, ok := rowByID(rep, id)
	if !ok {
		t.Fatalf("falta el id %s en el catálogo", id)
	}
	return r.Orig
}

func TestExtractFindsExpectedRows(t *testing.T) {
	m := fixture.New(t.TempDir())
	rep, err := loc.Extract(loc.Options{ProjectDir: m.Root})
	if err != nil {
		t.Fatal(err)
	}

	// System: gameTitle + 2 elementos + 4 términos = 7
	// Map001: displayName + 2 diálogos + 2 opciones + 1 condición + 1 scroll
	//         + 1 nombre = 8
	// Actors: name + nickname + profile = 3; Items: name + description = 2
	if rep.Total != 20 {
		t.Fatalf("Total = %d (se esperaban 20): %+v", rep.Total, rep.Files)
	}
	if rep.Files["System.json"] != 7 || rep.Files["Map001.json"] != 8 ||
		rep.Files["Actors.json"] != 3 || rep.Files["Items.json"] != 2 {
		t.Fatalf("por archivo: %v", rep.Files)
	}

	checks := map[string]string{
		"System.json#/gameTitle":                              "Mini Quest",
		"System.json#/elements/0":                             "Físico",
		"System.json#/terms/basic/level":                      "Nivel",
		"System.json#/terms/messages/alwaysDash":              "Correr siempre",
		"Map001.json#/displayName":                            "Pradera",
		"Map001.json#/events/0/pages/0/list/1/parameters/0":   "¡Hola, héroe!",
		"Map001.json#/events/0/pages/0/list/3/parameters/0/0": "Sí",
		"Map001.json#/events/0/pages/0/list/3/parameters/0/1": "No",
		"Map001.json#/events/0/pages/0/list/4/parameters/1":   "Sí",
		"Map001.json#/events/0/pages/1/list/2/parameters/0":   "Texto que se desplaza…",
		"Map001.json#/events/0/pages/1/list/3/parameters/1":   "Sir Hero",
		"Actors.json#/0/name":                                 "Hero",
		"Actors.json#/0/nickname":                             "Valiente",
		"Items.json#/1/name":                                  "Poción",
		"Items.json#/1/description":                           "Recupera 50 PV.",
	}
	for id, want := range checks {
		if got := origOf(t, rep, id); got != want {
			t.Errorf("%s = %q (quería %q)", id, got, want)
		}
	}

	// comentarios, scripts y notas NO se extraen
	for _, banned := range []string{"NOTA interna", "skip me", "<plugin:keep>"} {
		for _, r := range rep.Rows {
			if strings.Contains(r.Orig, banned) {
				t.Errorf("el texto %q no debía extraerse (id %s)", banned, r.ID)
			}
		}
	}
}

func TestApplyRoundTripUntouched(t *testing.T) {
	m := fixture.New(t.TempDir())
	dataDir := filepath.Join(m.Root, "data")
	snapshot := map[string][]byte{}
	entries, _ := os.ReadDir(dataDir)
	for _, e := range entries {
		raw, _ := os.ReadFile(filepath.Join(dataDir, e.Name()))
		snapshot[e.Name()] = raw
	}

	csvPath := filepath.Join(t.TempDir(), "catalogo.csv")
	rep, err := loc.Extract(loc.Options{ProjectDir: m.Root})
	if err != nil {
		t.Fatal(err)
	}
	if err := loc.WriteCatalog(csvPath, rep.Rows); err != nil {
		t.Fatal(err)
	}
	ares, err := loc.Apply(loc.ApplyOptions{ProjectDir: m.Root, CSVPath: csvPath})
	if err != nil {
		t.Fatal(err)
	}
	if ares.Applied != 0 || ares.FilesChanged != 0 || ares.Pending != rep.Total {
		t.Fatalf("apply sin traducciones: %+v", ares)
	}
	for name, raw := range snapshot {
		now, _ := os.ReadFile(filepath.Join(dataDir, name))
		if !bytes.Equal(raw, now) {
			t.Errorf("%s cambió sin traducciones", name)
		}
	}
}

func TestApplyWritesTranslations(t *testing.T) {
	m := fixture.New(t.TempDir())
	csvPath := filepath.Join(t.TempDir(), "es.csv")
	catalog := []loc.Row{
		{ID: "System.json#/gameTitle", Orig: "Mini Quest", Tran: "Mini Aventura"},
		{ID: "Actors.json#/0/name", Orig: "Hero", Tran: "Héroe"},
		{ID: "Map001.json#/events/0/pages/0/list/1/parameters/0", Orig: "¡Hola, héroe!", Tran: "¡Hola!"},
	}
	if err := loc.WriteCatalog(csvPath, catalog); err != nil {
		t.Fatal(err)
	}
	ares, err := loc.Apply(loc.ApplyOptions{ProjectDir: m.Root, CSVPath: csvPath})
	if err != nil {
		t.Fatal(err)
	}
	if ares.Applied != 3 || ares.FilesChanged != 3 || ares.Pending != 0 {
		t.Fatalf("apply: %+v", ares)
	}

	sysRaw, _ := os.ReadFile(filepath.Join(m.Root, "data", "System.json"))
	sys, err := loc.Decode(sysRaw)
	if err != nil {
		t.Fatal(err)
	}
	gt, _ := sys.Lookup("/gameTitle")
	if gt.Str != "Mini Aventura" {
		t.Fatalf("gameTitle = %q", gt.Str)
	}
	if sys.Keys[0] != "gameTitle" {
		t.Errorf("el orden de claves no se conservó: %v", sys.Keys)
	}
	if bytes.Contains(sysRaw, []byte("Mini Quest")) {
		t.Errorf("el original sigue en System.json")
	}

	// Items.json no tiene traducciones: queda byte-idéntico
	items, _ := os.ReadFile(filepath.Join(m.Root, "data", "Items.json"))
	if !bytes.Contains(items, []byte("  null,\n")) {
		t.Errorf("Items.json se reescribió sin necesidad")
	}
}

func TestApplyStaleAndMissing(t *testing.T) {
	m := fixture.New(t.TempDir())
	csvPath := filepath.Join(t.TempDir(), "es.csv")
	catalog := []loc.Row{
		{ID: "Actors.json#/0/name", Orig: "OtroNombre", Tran: "Héroe"}, // desfasado
		{ID: "Actors.json#/999/name", Orig: "x", Tran: "y"},            // inexistente
	}
	if err := loc.WriteCatalog(csvPath, catalog); err != nil {
		t.Fatal(err)
	}
	ares, err := loc.Apply(loc.ApplyOptions{ProjectDir: m.Root, CSVPath: csvPath})
	if err != nil {
		t.Fatal(err)
	}
	if ares.Applied != 0 || ares.FilesChanged != 0 {
		t.Fatalf("nada debía aplicarse: %+v", ares)
	}
	if len(ares.Stale) != 1 || ares.Stale[0] != catalog[0].ID {
		t.Errorf("stale = %v", ares.Stale)
	}
	if len(ares.Missing) != 1 || ares.Missing[0] != catalog[1].ID {
		t.Errorf("missing = %v", ares.Missing)
	}
	rep, _ := loc.Extract(loc.Options{ProjectDir: m.Root})
	if origOf(t, rep, "Actors.json#/0/name") != "Hero" {
		t.Errorf("el original cambió por un apply desfasado")
	}
}

func TestPrefillOnReextract(t *testing.T) {
	m := fixture.New(t.TempDir())
	csvPath := filepath.Join(t.TempDir(), "es.csv")
	// traducir la opción 102 «Sí» — la etiqueta 402 (mismo original) se
	// rellena sola en la siguiente extracción
	catalog := []loc.Row{
		{ID: "Map001.json#/events/0/pages/0/list/3/parameters/0/0", Orig: "Sí", Tran: "Vale"},
	}
	if err := loc.WriteCatalog(csvPath, catalog); err != nil {
		t.Fatal(err)
	}
	rep, err := loc.Extract(loc.Options{ProjectDir: m.Root, MergeFrom: csvPath})
	if err != nil {
		t.Fatal(err)
	}
	if rep.Merged != 1 || rep.Prefilled < 1 {
		t.Fatalf("merged=%d prefilled=%d", rep.Merged, rep.Prefilled)
	}
	r402, ok := rowByID(rep, "Map001.json#/events/0/pages/0/list/4/parameters/1")
	if !ok || r402.Tran != "Vale" {
		t.Errorf("la condición 402 no se rellenó: %+v", r402)
	}
}

func TestCSVQuotesMultilineRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "raro.csv")
	rows := []loc.Row{
		{ID: "Map001.json#/a", Orig: `Dijo "vamos", ¿no?`, Tran: "He said \"go\", right?", Ref: "con comillas"},
		{ID: "Map001.json#/b", Orig: "línea 1\nlínea 2", Tran: "line 1\nline 2", Ref: "multilínea, con coma"},
		{ID: "Map001.json#/c", Orig: "tab\taquí", Tran: "", Ref: ""},
	}
	if err := loc.WriteCatalog(path, rows); err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(path)
	if !bytes.HasPrefix(raw, []byte{0xEF, 0xBB, 0xBF}) {
		t.Errorf("falta el BOM UTF-8")
	}
	got, err := loc.ReadCatalog(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != len(rows) {
		t.Fatalf("filas = %d", len(got))
	}
	for i := range rows {
		if got[i] != rows[i] {
			t.Errorf("fila %d = %+v (quería %+v)", i, got[i], rows[i])
		}
	}
}

func TestJSONRoundTripByteIdentical(t *testing.T) {
	src := `{"a":1,"lista":[null,"text «es»",true,{"z":0,"b":-1.5e2}],"u":"café"}`
	n, err := loc.Decode([]byte(src))
	if err != nil {
		t.Fatal(err)
	}
	out, err := n.Encode()
	if err != nil {
		t.Fatal(err)
	}
	if string(out) != src {
		t.Errorf("round-trip:\n got  %s\n want %s", out, src)
	}
}
