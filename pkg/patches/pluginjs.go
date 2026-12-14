package patches

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// manifestEntryRe builds the duplicate-detection regex for a plugin name.
func manifestEntryRe(name string) *regexp.Regexp {
	return regexp.MustCompile(`"name"\s*:\s*"` + regexp.QuoteMeta(name) + `"`)
}

// WritePlugin installs a patch plugin into a project: writes the plugin
// source to js/plugins/<file> (only when missing or different) and appends
// its entry to js/plugins.js (only when the name is not registered yet).
// Idempotent. Returns true when something was written.
func WritePlugin(root, file, source, name, description string) (bool, error) {
	changed := false

	// 1) plugin file
	pluginsDir := filepath.Join(root, "js", "plugins")
	if err := os.MkdirAll(pluginsDir, 0o755); err != nil {
		return false, err
	}
	pluginPath := filepath.Join(pluginsDir, file)
	prev, err := os.ReadFile(pluginPath)
	switch {
	case os.IsNotExist(err):
		if err := os.WriteFile(pluginPath, []byte(source), 0o644); err != nil {
			return false, err
		}
		changed = true
	case err != nil:
		return false, err
	case string(prev) != source:
		if err := os.WriteFile(pluginPath, []byte(source), 0o644); err != nil {
			return false, err
		}
		changed = true
	}

	// 2) plugins.js manifest
	manifest := filepath.Join(root, "js", "plugins.js")
	mb, err := os.ReadFile(manifest)
	if err != nil {
		return false, fmt.Errorf("patches: %w", err)
	}
	src := string(mb)
	if manifestEntryRe(name).MatchString(src) {
		return changed, nil
	}
	trimmed := strings.TrimRight(src, " \t\r\n")
	idx := strings.LastIndex(trimmed, "];")
	if idx < 0 {
		return changed, fmt.Errorf("patches: plugins.js sin '];' de cierre (formato inesperado)")
	}
	entry := ` {"name":"` + name + `","status":true,"description":"` + description + `","parameters":{}}`
	out := trimmed[:idx] + "," + entry + "\n" + trimmed[idx:] + "\n"
	if err := os.WriteFile(manifest, []byte(out), 0o644); err != nil {
		return changed, err
	}
	return true, nil
}

var headRe = regexp.MustCompile(`(?is)(<head[^>]*>)`)

// injectHeadScript places a <script> snippet right after <head> (before any
// game script, so it also covers early load failures) tagged with the given
// marker comment for idempotency. Fallback: after <html…> or, in a last
// resort, at the very beginning of the document.
func injectHeadScript(root, marker, source string) (bool, error) {
	index := filepath.Join(root, "index.html")
	ib, err := os.ReadFile(index)
	if err != nil {
		return false, fmt.Errorf("patches: %w", err)
	}
	src := string(ib)
	if strings.Contains(src, marker) {
		return false, nil
	}
	snippet := "<!-- " + marker + " -->\n<script>\n" + source + "\n</script>"
	loc := headRe.FindStringIndex(src)
	if loc != nil {
		at := loc[1]
		out := src[:at] + "\n" + snippet + "\n" + src[at:]
		return true, os.WriteFile(index, []byte(out), 0o644)
	}
	if i := strings.Index(strings.ToLower(src), "<html"); i >= 0 {
		if j := strings.Index(src[i:], ">"); j >= 0 {
			at := i + j + 1
			out := src[:at] + "\n" + snippet + "\n" + src[at:]
			return true, os.WriteFile(index, []byte(out), 0o644)
		}
	}
	out := snippet + "\n" + src
	return true, os.WriteFile(index, []byte(out), 0o644)
}
