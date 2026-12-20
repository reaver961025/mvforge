package mcp

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/reaver961025/mvforge/internal/fixture"
)

// TestDoctorAndLocTools ejercita mvforge_doctor y mvforge_loc_extract/apply
// end-to-end sobre el fixture: los mismos resultados que el CLI.
func TestDoctorAndLocTools(t *testing.T) {
	ctx := context.Background()
	server := NewServer()
	ct, st := mcp.NewInMemoryTransports()
	go func() {
		_ = server.Run(ctx, st)
	}()
	client := mcp.NewClient(&mcp.Implementation{Name: "test-client", Version: "0"}, nil)
	session, err := client.Connect(ctx, ct, nil)
	if err != nil {
		t.Fatalf("client.Connect: %v", err)
	}
	defer session.Close()

	m := fixture.New(t.TempDir())

	// doctor: veredicto y sección runtime presentes
	var doc struct {
		Verdict struct{ Ok bool } `json:"verdict"`
		Runtime string            `json:"runtime"`
	}
	res, err := session.CallTool(ctx, &mcp.CallToolParams{
		Name:      "mvforge_doctor",
		Arguments: map[string]any{"project": m.Root},
	})
	if err != nil {
		t.Fatalf("CallTool doctor: %v", err)
	}
	if err := decodeCallResult(t, res, &doc); err != nil {
		t.Fatal(err)
	}
	if doc.Runtime == "" {
		t.Error("doctor: sección runtime vacía")
	}

	// loc extract: catálogo con textos del fixture
	var lex struct {
		CSV   string         `json:"csv"`
		Total int            `json:"total"`
		Files map[string]int `json:"files"`
	}
	res, err = session.CallTool(ctx, &mcp.CallToolParams{
		Name:      "mvforge_loc_extract",
		Arguments: map[string]any{"project": m.Root},
	})
	if err != nil {
		t.Fatalf("CallTool loc_extract: %v", err)
	}
	if err := decodeCallResult(t, res, &lex); err != nil {
		t.Fatal(err)
	}
	if lex.Total == 0 {
		t.Fatal("loc_extract: catálogo sin textos")
	}
	if _, err := os.Stat(lex.CSV); err != nil {
		t.Fatalf("loc_extract: CSV no creado: %v", err)
	}

	// loc apply sobre una copia: el original queda intacto
	var lap struct {
		Summary string `json:"summary"`
		Target  string `json:"target"`
	}
	out := filepath.Join(t.TempDir(), "translated")
	res, err = session.CallTool(ctx, &mcp.CallToolParams{
		Name: "mvforge_loc_apply",
		Arguments: map[string]any{
			"project": m.Root,
			"csv":     lex.CSV,
			"out":     out,
		},
	})
	if err != nil {
		t.Fatalf("CallTool loc_apply: %v", err)
	}
	if err := decodeCallResult(t, res, &lap); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(lap.Target, out) {
		t.Errorf("loc_apply: destino inesperado %s", lap.Target)
	}
	if lap.Summary == "" {
		t.Error("loc_apply: summary vacío")
	}
}

// decodeCallResult extrae el structured content del resultado y lo
// deserializa en v (el SDK tipa el output de cada tool).
func decodeCallResult(t *testing.T, res *mcp.CallToolResult, v any) error {
	t.Helper()
	if res.StructuredContent == nil {
		t.Fatal("resultado sin structured content")
	}
	b, err := json.Marshal(res.StructuredContent)
	if err != nil {
		return err
	}
	return json.Unmarshal(b, v)
}
