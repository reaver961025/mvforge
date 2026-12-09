package mcp

import (
	"context"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// TestServerToolsAndSkills levanta el servidor con un cliente in-memory y
// valida las tools y los recursos de skills end-to-end.
func TestServerToolsAndSkills(t *testing.T) {
	ctx := context.Background()
	server := NewServer()
	ct, st := mcp.NewInMemoryTransports()
	go func() {
		if err := server.Run(ctx, st); err != nil {
			t.Errorf("server.Run: %v", err)
		}
	}()

	client := mcp.NewClient(&mcp.Implementation{Name: "test-client", Version: "0"}, nil)
	session, err := client.Connect(ctx, ct, nil)
	if err != nil {
		t.Fatalf("client.Connect: %v", err)
	}
	defer session.Close()

	// listar tools
	tools, err := session.ListTools(ctx, nil)
	if err != nil {
		t.Fatalf("ListTools: %v", err)
	}
	names := map[string]bool{}
	for _, tool := range tools.Tools {
		names[tool.Name] = true
	}
	for _, want := range []string{
		"mvforge_version", "mvforge_check_webview", "mvforge_analyze_project",
		"mvforge_build", "mvforge_doctor", "mvforge_loc_extract",
		"mvforge_loc_apply", "mvforge_decrypt_assets", "mvforge_encrypt_assets",
	} {
		if !names[want] {
			t.Errorf("falta tool %q (tools=%v)", want, names)
		}
	}

	// llamar mvforge_version
	if _, err := session.CallTool(ctx, &mcp.CallToolParams{Name: "mvforge_version"}); err != nil {
		t.Fatalf("CallTool version: %v", err)
	}

	// listar recursos (skills)
	rr, err := session.ListResources(ctx, nil)
	if err != nil {
		t.Fatalf("ListResources: %v", err)
	}
	slugs := map[string]bool{}
	for _, r := range rr.Resources {
		slugs[r.URI] = true
	}
	for _, want := range []string{
		"mvforge://skills/usage", "mvforge://skills/build",
		"mvforge://skills/config", "mvforge://skills/troubleshooting",
	} {
		if !slugs[want] {
			t.Errorf("falta skill %q (uris=%v)", want, slugs)
		}
	}

	// leer una skill
	out, err := session.ReadResource(ctx, &mcp.ReadResourceParams{URI: "mvforge://skills/usage"})
	if err != nil {
		t.Fatalf("ReadResource: %v", err)
	}
	if len(out.Contents) == 0 || out.Contents[0].Text == "" {
		t.Fatal("skill usage vacía")
	}
}
