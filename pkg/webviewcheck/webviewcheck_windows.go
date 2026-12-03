//go:build windows

package webviewcheck

import (
	"golang.org/x/sys/windows/registry"
)

// CheckWindows inspects the WebView2 runtime via the EdgeUpdate registry keys.
func CheckWindows() Result {
	r := Result{Platform: "windows"}

	roots := []struct {
		root registry.Key
		path string
	}{
		{registry.LOCAL_MACHINE, `SOFTWARE\WOW6432Node\Microsoft\EdgeUpdate\Clients\{F3017226-FE2A-4295-8BDF-00C3A3960765}`},
		{registry.LOCAL_MACHINE, `SOFTWARE\Microsoft\EdgeUpdate\Clients\{F3017226-FE2A-4295-8BDF-00C3A3960765}`},
		{registry.CURRENT_USER, `SOFTWARE\Microsoft\EdgeUpdate\Clients\{F3017226-FE2A-4295-8BDF-00C3A3960765}`},
	}
	for _, loc := range roots {
		k, err := registry.OpenKey(loc.root, loc.path, registry.QUERY_VALUE)
		if err != nil {
			continue
		}
		r.Found = true
		r.Source = loc.path
		if v, _, err := k.GetStringValue("pv"); err == nil {
			r.Version = v
		}
		k.Close()
		break
	}

	if !r.Found {
		// Chromium Edge includes WebView2; check for the browser itself.
		if _, err := registry.OpenKey(registry.LOCAL_MACHINE, `SOFTWARE\Microsoft\Windows\CurrentVersion\App Paths\msedge.exe`, registry.QUERY_VALUE); err == nil {
			r.Found = true
			r.Source = "msedge.exe (WebView2 incluido con Edge)"
			r.Notes = append(r.Notes, "Microsoft Edge está instalado: WebView2 está disponible.")
		}
	}
	if !r.Found {
		r.Instructions = append(r.Instructions,
			"No se detectó el runtime WebView2, requerido por taurin en Windows.",
			"Descarga e instala el Evergreen Runtime:",
			"https://developer.microsoft.com/microsoft-edge/webview2/",
			"(o distribuye el instalador fijo junto al juego).")
		return r
	}

	// WebView2 es Chromium: AVIF decodificado de forma nativa (Chromium 85+).
	r.AVIFSupported = true
	if r.Version == "" {
		r.Notes = append(r.Notes, "WebView2 detectado (versión no registrada).")
	} else {
		r.Notes = append(r.Notes, "WebView2 "+r.Version+" ✓ — AVIF nativo (Chromium).")
	}
	return r
}
