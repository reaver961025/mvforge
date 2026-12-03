package main

import (
	mcpSrv "github.com/reaver961025/mvforge/internal/mcp"
	"github.com/reaver961025/mvforge/internal/tui"
)

// runMCPServer arranca el servidor MCP (stdio o HTTP streamable).
func runMCPServer(mode, addr string) {
	if mode == "http" {
		if err := mcpSrv.ServeHTTP(addr); err != nil {
			fatal("mcp-http: %v", err)
		}
		return
	}
	if err := mcpSrv.ServeStdio(); err != nil {
		fatal("mcp: %v", err)
	}
}

func runTUI() {
	if err := tui.Run(); err != nil {
		fatal("tui: %v", err)
	}
}
