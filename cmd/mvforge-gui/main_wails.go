//go:build wails

package main

import (
	"os"

	"github.com/wailsapp/wails/v3/pkg/application"
)

// runWindow hosts the GUI in a native Wails v3 webview window pointed at the
// local server (same frontend + API as the browser fallback).
//
// Linux builds: use the purego backend to avoid cgo at build time —
//
//	CGO_ENABLED=0 go build -tags "wails,purego,gtk3" ./cmd/mvforge-gui
//
// (gtk3 → WebKit2GTK 4.1 at runtime, same webview taurin requires; purego
// loads the system libraries via dlopen, so the binary needs no Linux
// toolchain/sysroot to compile and no webkit at build time.)
func runWindow(url string) {
	app := application.New(application.Options{
		Name:        "mvforge",
		Description: "Releases mejorados de juegos RPG Maker MV (AVIF · poda · taurin)",
	})
	application.NewWindow(application.WebviewWindowOptions{
		Name:      "main",
		Title:     "mvforge — releases RPG Maker MV",
		Width:     980,
		Height:    780,
		MinWidth:  480,
		MinHeight: 560,
		URL:       url,
	})
	if err := app.Run(); err != nil {
		os.Stderr.WriteString("mvforge-gui (wails): " + err.Error() + "\n")
		os.Exit(1)
	}
}
