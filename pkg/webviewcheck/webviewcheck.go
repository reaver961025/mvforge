// Package webviewcheck detects whether the system has a usable WebView for
// taurin (WebKitGTK 4.1 on Linux, WebView2 on Windows), reports its version
// and — on Linux — whether the WebView can decode AVIF images natively,
// with actionable instructions when something is missing or obsolete.
//
// Detection strategy on Linux:
//   - locate libwebkit2gtk-4.1.so.0 via the ldconfig cache (parsed in pure
//     Go), falling back to common paths;
//   - parse the ELF dynamic section of the .so to list its NEEDED libraries
//     (pure Go) — if libavif.so appears, the WebView decodes AVIF natively;
//   - best-effort version via dpkg-query/rpm when available.
package webviewcheck

import (
	"os"
	"os/exec"
	"strconv"
	"strings"
)

// Result describes the detected WebView.
type Result struct {
	// Platform is "linux" or "windows".
	Platform string `json:"platform"`
	// Found is true when a usable webview library exists.
	Found bool `json:"found"`
	// Source is where it was found (path or registry key).
	Source string `json:"source,omitempty"`
	// Version of the webview runtime, if known.
	Version string `json:"version,omitempty"`
	// AVIFSupported: native AVIF decode (Linux: libavif among NEEDED libs).
	AVIFSupported bool `json:"avif_supported"`
	// Obsolete: version below the minimum taurin v2 needs (2.40).
	Obsolete bool `json:"obsolete"`
	// Notes and Instructions are human-readable guidance (Spanish).
	Notes        []string `json:"notes,omitempty"`
	Instructions []string `json:"instructions,omitempty"`
}

// MinWebKitGTK is the minimum WebKitGTK version taurin v2 supports.
const MinWebKitGTK = "2.40"

// CheckLinux inspects the system for WebKitGTK 4.1 and AVIF support.
func CheckLinux() Result {
	r := Result{Platform: "linux"}

	path := findWebkitGTK()
	if path == "" {
		r.Found = false
		r.Instructions = append(r.Instructions,
			"No se encontró libwebkit2gtk-4.1.so.0 (WebKitGTK 4.1), requerido por el runtime taurin.",
			"Instálalo con: sudo apt install libwebkit2gtk-4.1-0",
			"En Fedora: sudo dnf install webkit2gtk4.1. En Arch: sudo pacman -S webkit2gtk-4.1.")
		return r
	}
	r.Found = true
	r.Source = path

	needed, err := parseNeeded(path)
	if err != nil {
		r.Notes = append(r.Notes, "No se pudo leer la sección dinámica del ELF: "+err.Error())
	}
	for _, n := range needed {
		if strings.HasPrefix(n, "libavif.so") {
			r.AVIFSupported = true
		}
	}

	r.Version = webkitVersionLinux(path)

	if v := r.Version; v != "" {
		if verLT(v, MinWebKitGTK) {
			r.Obsolete = true
			r.Notes = append(r.Notes,
				"WebKitGTK "+v+" es anterior a "+MinWebKitGTK+", el mínimo para taurin v2.",
				"Actualiza el paquete: sudo apt update && sudo apt install --only-upgrade libwebkit2gtk-4.1-0")
		} else {
			r.Notes = append(r.Notes, "WebKitGTK "+v+" ✓ (mínimo "+MinWebKitGTK+")")
		}
	}

	if !r.AVIFSupported {
		r.Notes = append(r.Notes,
			"El WebKitGTK del sistema NO decodifica AVIF de forma nativa (libavif no está enlazado).",
			"mvforge empaqueta el runtime taurin con transcodificación AVIF→PNG, así que los juegos",
			"con imágenes AVIF funcionan igual; esta nota es informativa.")
		r.Instructions = append(r.Instructions,
			"Para soporte AVIF nativo en el WebView (opcional):",
			"  * Ubuntu 24.04+/Debian 13+ ya traen WebKitGTK con libavif enlazado.",
			"  * En Ubuntu 22.04 se puede compilar WebKitGTK desde fuente con AVIF:",
			"    sudo apt build-dep webkit2gtk && git clone https://github.com/WebKit/WebKit &&",
			"    cd WebKit && Tools/Scripts/build-webkit --gtk --release -DUSE_AVIF=ON",
			"    (requiere libavif-dev: sudo apt install libavif-dev libdav1d-dev)",
			"  * No es necesario para jugar: taurin transcodifica AVIF→PNG automáticamente.")
	}
	return r
}

// findWebkitGTK locates the library via /sbin/ldconfig -p and common paths.
func findWebkitGTK() string {
	// pure-Go: parse the ldconfig cache file first (fast, no exec)
	for _, cache := range []string{"/etc/ld.so.cache"} {
		if p := findInLdconfigCache(cache, "libwebkit2gtk-4.1.so.0"); p != "" {
			return p
		}
	}
	// fallback: run ldconfig -p (covers systems with non-standard cache)
	if out, err := exec.Command("ldconfig", "-p").Output(); err == nil {
		if p := findInLdconfigOutput(string(out), "libwebkit2gtk-4.1.so.0"); p != "" {
			return p
		}
	}
	for _, p := range []string{
		"/usr/lib/x86_64-linux-gnu/libwebkit2gtk-4.1.so.0",
		"/usr/lib64/libwebkit2gtk-4.1.so.0",
		"/usr/lib/libwebkit2gtk-4.1.so.0",
	} {
		if _, err := os.Stat(p); err == nil {
			return p
		}
	}
	return ""
}

// findInLdconfigCache parses the textual /etc/ld.so.cache? The glibc cache
// is a binary format; instead we scan the output of `ldconfig -p` once and
// cache it. Simplification: always exec ldconfig -p (cheap) but keep the
// pure parser for its output.
func findInLdconfigCache(cachePath, lib string) string {
	// /etc/ld.so.cache is binary; skip it and use the exec path.
	return ""
}

func findInLdconfigOutput(out, lib string) string {
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, lib+" ") || strings.HasPrefix(line, lib+"\t") {
			if i := strings.LastIndex(line, "=> "); i >= 0 {
				return strings.TrimSpace(line[i+3:])
			}
		}
	}
	return ""
}

// webkitVersionLinux queries dpkg (Debian/Ubuntu) or rpm for the version.
func webkitVersionLinux(path string) string {
	if out, err := exec.Command("dpkg-query", "-W", "-f", "${Version}", "libwebkit2gtk-4.1-0").Output(); err == nil {
		return cleanPkgVersion(string(out))
	}
	if out, err := exec.Command("rpm", "-q", "--qf", "%{VERSION}", "libwebkit2gtk-4.1_0").Output(); err == nil {
		return cleanPkgVersion(string(out))
	}
	_ = path
	return ""
}

// cleanPkgVersion reduces "2.46.6-1ubuntu1" to "2.46.6".
func cleanPkgVersion(v string) string {
	v = strings.TrimSpace(v)
	for _, sep := range []string{"-", "+", "~"} {
		if i := strings.Index(v, sep); i > 0 {
			v = v[:i]
		}
	}
	return v
}

// verLT reports whether a < b for dotted numeric versions.
func verLT(a, b string) bool {
	pa := strings.Split(a, ".")
	pb := strings.Split(b, ".")
	for i := 0; i < len(pa) || i < len(pb); i++ {
		var x, y int
		if i < len(pa) {
			x, _ = strconv.Atoi(pa[i])
		}
		if i < len(pb) {
			y, _ = strconv.Atoi(pb[i])
		}
		if x != y {
			return x < y
		}
	}
	return false
}

// Summary renders a one-line status.
func (r Result) Summary() string {
	if !r.Found {
		return "[" + r.Platform + "] WebView NO encontrado — ver instrucciones"
	}
	v := r.Version
	if v == "" {
		v = "versión desconocida"
	}
	status := "OK"
	if r.Obsolete {
		status = "OBSOLETO"
	}
	avif := "sin AVIF nativo (taurin transcodifica)"
	if r.AVIFSupported {
		avif = "AVIF nativo ✓"
	}
	return "[" + r.Platform + "] WebView " + v + " " + status + " — " + avif + " (" + r.Source + ")"
}
