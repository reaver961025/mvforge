// Package errlog injects the MVForge error logger plugin into a staged RPG
// Maker MV project: the plugin file lands in js/plugins/, its entry is
// appended to the js/plugins.js manifest and a tiny bootstrapper is injected
// into index.html so even early script-load crashes are captured.
//
// At runtime the plugin writes errors (with full stack traces) to error.log
// next to the game executable via the taurin command `mvforge_error_log`,
// with localStorage as a browser-side backup.
package errlog

import (
	"embed"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

//go:embed plugin.js bootstrap.js
var assets embed.FS

// PluginFile is the file name inside js/plugins/.
const PluginFile = "MVForgeErrorLogger.js"

// PluginName is the plugin manifest name.
const PluginName = "MVForgeErrorLogger"

// PluginSource returns the plugin JS.
func PluginSource() string { return string(mustRead("plugin.js")) }

// BootstrapSource returns the early <head> snippet.
func BootstrapSource() string { return string(mustRead("bootstrap.js")) }

func mustRead(name string) []byte {
	b, err := assets.ReadFile(name)
	if err != nil {
		panic(err)
	}
	return b
}

// Inject adds the error logger to the project rooted at root.
// It is idempotent. Returns true when something was written.
func Inject(root string) (bool, error) {
	changed := false

	// 1) plugin file
	pluginsDir := filepath.Join(root, "js", "plugins")
	if err := os.MkdirAll(pluginsDir, 0o755); err != nil {
		return false, err
	}
	pluginPath := filepath.Join(pluginsDir, PluginFile)
	if _, err := os.Stat(pluginPath); os.IsNotExist(err) {
		if err := os.WriteFile(pluginPath, []byte(PluginSource()), 0o644); err != nil {
			return false, err
		}
		changed = true
	}

	// 2) plugins.js manifest
	manifest := filepath.Join(root, "js", "plugins.js")
	mb, err := os.ReadFile(manifest)
	if err != nil {
		return false, fmt.Errorf("errlog: %w", err)
	}
	src := string(mb)
	if !manifestHasPlugin(src) {
		out, err2 := appendManifestEntry(src)
		if err2 != nil {
			return false, err2
		}
		if err := os.WriteFile(manifest, []byte(out), 0o644); err != nil {
			return false, err
		}
		changed = true
	}

	// 3) index.html bootstrap
	index := filepath.Join(root, "index.html")
	ib, err := os.ReadFile(index)
	if err != nil {
		return false, fmt.Errorf("errlog: %w", err)
	}
	isrc := string(ib)
	if !strings.Contains(isrc, "mvforge-bootstrap") {
		out, err2 := injectBootstrap(isrc)
		if err2 != nil {
			return false, err2
		}
		if err := os.WriteFile(index, []byte(out), 0o644); err != nil {
			return false, err
		}
		changed = true
	}
	return changed, nil
}

var nameRe = regexp.MustCompile(`"name"\s*:\s*"` + regexp.QuoteMeta(PluginName) + `"`)

func manifestHasPlugin(manifest string) bool {
	return nameRe.MatchString(manifest)
}

// appendManifestEntry inserts our plugin object before the closing ];
func appendManifestEntry(src string) (string, error) {
	trimmed := strings.TrimRight(src, " \t\r\n")
	idx := strings.LastIndex(trimmed, "];")
	if idx < 0 {
		return "", fmt.Errorf("errlog: plugins.js sin '];' de cierre (formato inesperado)")
	}
	entry := ` {"name":"` + PluginName + `","status":true,"description":"Runtime error logging with stack traces (injected by mvforge)","parameters":{}}`
	out := trimmed[:idx] + "," + entry + "\n" + trimmed[idx:] + "\n"
	return out, nil
}

var headRe = regexp.MustCompile(`(?is)(<head[^>]*>)`)

// injectBootstrap places the snippet right after <head>. The JS body needs
// its own <script> wrapper: raw JavaScript inside the HTML would render as
// plain text (the browser would never execute it).
func injectBootstrap(src string) (string, error) {
	loc := headRe.FindStringIndex(src)
	snippet := "<script>\n" + BootstrapSource() + "\n</script>"
	if loc == nil {
		// fallback: after <html...> or at the very beginning
		if i := strings.Index(strings.ToLower(src), "<html"); i >= 0 {
			if j := strings.Index(src[i:], ">"); j >= 0 {
				at := i + j + 1
				return src[:at] + "\n" + snippet + "\n" + src[at:], nil
			}
		}
		return "\n" + snippet + "\n" + src, nil
	}
	at := loc[1]
	return src[:at] + "\n" + snippet + "\n" + src[at:], nil
}
