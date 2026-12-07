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
