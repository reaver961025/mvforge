// Helpers de sistema de archivos y extracción de metadatos compartidos
// por los adaptadores de motor.
package engine

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

// Subdirs devuelve las subcarpetas inmediatas de dir, ordenadas. Un dir
// inexistente devuelve nil.
func Subdirs(dir string) []string {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var out []string
	for _, e := range entries {
		if e.IsDir() {
			out = append(out, e.Name())
		}
	}
	sort.Strings(out)
	return out
}

// Files devuelve todo fichero regular bajo dir (recursivo), ordenado.
func Files(dir string) []string {
	var out []string
	_ = filepath.WalkDir(dir, func(path string, d os.DirEntry, err error) error {
		if err == nil && d.Type().IsRegular() {
			out = append(out, path)
		}
		return nil
	})
	sort.Strings(out)
	return out
}

// FilterExt devuelve los archivos de files cuya extensión (minúsculas) esté
// en exts.
func FilterExt(files []string, exts ...string) []string {
	var out []string
	for _, f := range files {
		e := strings.ToLower(filepath.Ext(f))
		for _, want := range exts {
			if e == want {
				out = append(out, f)
				break
			}
		}
	}
	return out
}

// titleRe extrae el <title> de un index.html.
var titleRe = regexp.MustCompile(`(?is)<title[^>]*>(.*?)</title>`)

// ExtractTitle lee indexHTML y devuelve su <title> ("" si no hay).
func ExtractTitle(indexHTML string) string {
	b, err := os.ReadFile(indexHTML)
	if err != nil {
		return ""
	}
	m := titleRe.FindSubmatch(b)
	if m == nil {
		return ""
	}
	return strings.TrimSpace(string(m[1]))
}

// PluginNames parsea el manifiesto js/plugins.js y devuelve los nombres de
// plugin en orden. El formato lo comparten MV y MZ (var $plugins = [...]).
func PluginNames(root string) []string {
	b, err := os.ReadFile(filepath.Join(root, "js", "plugins.js"))
	if err != nil {
		return nil
	}
	re := regexp.MustCompile(`"name"\s*:\s*"((?:[^"\\]|\\.)*)"`)
	var out []string
	for _, m := range re.FindAllSubmatch(b, -1) {
		out = append(out, unescapeJS(string(m[1])))
	}
	return out
}

// PluginNamesOf devuelve los nombres de plugin del proyecto (alias del
// método de conveniencia; el formato de js/plugins.js lo comparten MV y MZ).
func (p *Project) PluginNames() []string {
	if p == nil {
		return nil
	}
	return PluginNames(p.Root)
}

// HasPlugin informa si la lista de plugins del proyecto ya contiene name.
func HasPlugin(root, name string) bool {
	for _, n := range PluginNames(root) {
		if n == name {
			return true
		}
	}
	return false
}

// HasPlugin informa si la lista de plugins ya contiene name (método de
// conveniencia sobre el Root del proyecto).
func (p *Project) HasPlugin(name string) bool {
	if p == nil {
		return false
	}
	return HasPlugin(p.Root, name)
}

func unescapeJS(s string) string {
	r := strings.NewReplacer(`\"`, `"`, `\\`, `\`, `\n`, "\n", `\t`, "\t")
	return r.Replace(s)
}

// readJSON lee y decodifica un archivo JSON en v; false si no existe o
// falla el decode (los proyectos con JSON corrupto degradan a defaults).
func readJSON(path string, v any) bool {
	b, err := os.ReadFile(path)
	if err != nil {
		return false
	}
	return json.Unmarshal(b, v) == nil
}
