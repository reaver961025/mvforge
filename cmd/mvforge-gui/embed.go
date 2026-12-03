package main

import "embed"

type embedFS = embed.FS

// gui embeds the compiled Svelte frontend (frontend/dist) so a single binary
// serves the GUI.
//
//go:embed all:frontend/dist
var frontendFS embedFS
