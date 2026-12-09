// Package version is the single source of truth for the mvforge version
// across all interfaces (CLI banner, MCP server, GUI API).
package version

// Version is the current mvforge release.
const Version = "0.11.0"

// UserAgent returns the identification string for the MCP server.
func UserAgent() string { return "mvforge/" + Version }
