//go:build !wails

package main

import (
	"os/exec"
	"runtime"
)

// runWindow opens the system browser (fallback host for the GUI).
func runWindow(url string) {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "windows":
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", url)
	case "darwin":
		cmd = exec.Command("open", url)
	default:
		cmd = exec.Command("xdg-open", url)
	}
	_ = cmd.Start()
	select {} // mantener vivo el servidor
}
