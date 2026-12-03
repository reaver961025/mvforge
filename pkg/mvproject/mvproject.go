// Package mvproject detects and describes an RPG Maker MV game project.
//
// An MV project (as saved by the RPG Maker MV editor) is a directory that
// contains an index.html entry point plus the js/, data/, img/ and audio/
// trees. Some deployments (NW.js packages, some editors) nest all of that
// inside a www/ folder; Detect() handles both layouts and reports the real
// project root.
package mvproject

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

// Project is a parsed RPG Maker MV project.
type Project struct {
	// Root is the directory that directly contains index.html.
	Root string `json:"root"`
	// Title is extracted from index.html <title> (fallback: "Game").
	Title string `json:"title"`
	// Width/Height come from package.json window section when present
	// (defaults 816x624, the MV editor defaults).
	Width  int    `json:"width"`
	Height int    `json:"height"`
	// Icon is the window icon path from package.json, relative to Root.
	Icon string `json:"icon,omitempty"`
}

// ErrNotMVProject is returned when a directory does not look like an MV game.
var ErrNotMVProject = errors.New("mvproject: directory is not an RPG Maker MV project (index.html + js/ + data/ not found)")

var titleRe = regexp.MustCompile(`(?is)<title[^>]*>(.*?)</title>`)

// Detect finds the MV project inside path (either directly or under www/)
// and parses its metadata.
func Detect(path string) (*Project, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	info, err := os.Stat(abs)
	if err != nil {
		return nil, err
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("%w: %s is not a directory", ErrNotMVProject, abs)
	}

	root := abs
	if !isMVRoot(root) {
		if isMVRoot(filepath.Join(abs, "www")) {
			root = filepath.Join(abs, "www")
		} else {
			return nil, fmt.Errorf("%w: %s", ErrNotMVProject, abs)
		}
	}

	p := &Project{Root: root, Title: "Game", Width: 816, Height: 624}
	if t := extractTitle(filepath.Join(root, "index.html")); t != "" {
		p.Title = t
	}
	if pkg, err := os.ReadFile(filepath.Join(root, "package.json")); err == nil {
		var w struct {
			Window struct {
				Title string  `json:"title"`
				Width float64 `json:"width"`
				Height float64 `json:"height"`
				Icon  string  `json:"icon"`
			} `json:"window"`
		}
		if json.Unmarshal(pkg, &w) == nil {
			if s := strings.TrimSpace(w.Window.Title); s != "" {
				p.Title = s
			}
			if w.Window.Width > 0 {
				p.Width = int(w.Window.Width)
			}
			if w.Window.Height > 0 {
				p.Height = int(w.Window.Height)
			}
			if w.Window.Icon != "" {
				p.Icon = w.Window.Icon
			}
		}
	}
	return p, nil
}

// isMVRoot reports whether dir has the MV layout we require.
func isMVRoot(dir string) bool {
	for _, f := range []string{"index.html", "js/main.js", "data"} {
		if st, err := os.Stat(filepath.Join(dir, f)); err != nil || st.IsDir() && f != "data" {
			return false
		}
	}
	return true
}

func extractTitle(indexHTML string) string {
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

// Subdirs returns the immediate subdirectories of dir (e.g. img/ -> pictures,
// tilesets...), sorted. Missing dir yields nil.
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

// Files returns every regular file under dir (recursively), sorted.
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

// Images returns all image files (png/jpg/jpeg) under img/, recursively.
func (p *Project) Images() []string {
	return filterExt(Files(filepath.Join(p.Root, "img")), ".png", ".jpg", ".jpeg")
}

// Audio returns all audio files under audio/, recursively.
func (p *Project) Audio() []string {
	return filterExt(Files(filepath.Join(p.Root, "audio")), ".ogg", ".m4a", ".wav", ".mp3")
}

// DataFiles returns all data JSON files under data/.
func (p *Project) DataFiles() []string {
	return filterExt(Files(filepath.Join(p.Root, "data")), ".json")
}

// JSFiles returns all JavaScript files under js/ (engine, libs and plugins).
func (p *Project) JSFiles() []string {
	return filterExt(Files(filepath.Join(p.Root, "js")), ".js")
}

// PluginNames parses js/plugins.js and returns the ordered plugin names.
func (p *Project) PluginNames() []string {
	b, err := os.ReadFile(filepath.Join(p.Root, "js", "plugins.js"))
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

// HasPlugin reports whether the plugin list already contains name.
func (p *Project) HasPlugin(name string) bool {
	for _, n := range p.PluginNames() {
		if n == name {
			return true
		}
	}
	return false
}

func filterExt(files []string, exts ...string) []string {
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

func unescapeJS(s string) string {
	r := strings.NewReplacer(`\"`, `"`, `\\`, `\`, `\n`, "\n", `\t`, "\t")
	return r.Replace(s)
}
