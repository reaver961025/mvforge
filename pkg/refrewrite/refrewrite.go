// Package refrewrite rewrites every reference to the converted images so the
// game keeps working after PNG/JPG -> AVIF conversion.
//
// Three layers of defense:
//
//  1. Engine patches: the standard RPG Maker MV loader functions build URLs as
//     folder + encodeURIComponent(filename) + '.png'; the suffix is switched to
//     '.avif' so every extension-less data reference resolves to the new files.
//  2. Literal rewrites: any quoted occurrence of "Name.png"/"Name.jpg" in
//     data/*.json, js/**/*.js and index.html whose Name exists as an .avif in
//     img/ is rewritten to "Name.avif" (covers plugin parameters and custom
//     loaders, e.g. Yanfly plugins with explicit extensions).
//  3. Runtime fallback: the vendored taurin serves X.png by reading X.avif
//     when X.png is missing, so anything missed here still loads.
package refrewrite

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

// Stats summarizes a rewrite run.
type Stats struct {
	FilesChanged  int      `json:"files_changed"`
	Replacements  int      `json:"replacements"`
	EnginePatches []string `json:"engine_patches"`
	RemainingRefs []string `json:"remaining_refs"` // file:line:text of leftover .png/.jpg references (informational)
}

// Rewrite applies all reference rewrites to the project rooted at root.
// img/ must already contain the .avif files (and may or may not still contain
// the originals). It is idempotent: running it twice changes nothing.
func Rewrite(root string) (*Stats, error) {
	names, err := collectAVIFNames(filepath.Join(root, "img"))
	if err != nil {
		return nil, err
	}
	st := &Stats{}

	// 1) engine patches on js/rpg_managers.js (or whichever js file holds the loader)
	engineFiles := []string{filepath.Join(root, "js", "rpg_managers.js")}
	for _, f := range engineFiles {
		if b, err := os.ReadFile(f); err == nil {
			nb, patched := patchEngineLoader(string(b))
			if patched {
				if err := os.WriteFile(f, []byte(nb), 0o644); err != nil {
					return nil, err
				}
				st.FilesChanged++
				st.EnginePatches = append(st.EnginePatches,
					fmt.Sprintf("%s: ImageManager loaders now append '.avif'", filepath.Base(f)))
			}
		}
	}

	// 2) literal rewrites across js/, data/ and index.html
	targets := collectTargets(root)
	for _, f := range targets {
		b, err := os.ReadFile(f)
		if err != nil {
			return nil, err
		}
		src := string(b)
		out, n := rewriteLiterals(src, names)
		// engine suffix pattern inside any file (covers plugins that copy the
		// core loader, e.g. request/reserve variants in plugin code)
		out, patched := patchEngineLoader(out)
		if out != src {
			if err := os.WriteFile(f, []byte(out), 0o644); err != nil {
				return nil, err
			}
			st.FilesChanged++
			if patched && filepath.Base(f) != "rpg_managers.js" {
				st.EnginePatches = append(st.EnginePatches,
					fmt.Sprintf("%s: loader suffix patched to .avif", rel(f, root)))
			}
		}
		st.Replacements += n
	}

	// 3) informational scan of leftovers
	st.RemainingRefs = scanRemaining(root)
	sort.Strings(st.EnginePatches)
	return st, nil
}

// loaderRe matches "folder + encodeURIComponent(filename) + '.png'" — the
// three standard MV entry points (loadBitmap, reserveBitmap, requestBitmap)
// and plugin copies of that pattern. Both quote styles are covered.
var loaderRe = regexp.MustCompile(`(encodeURIComponent\((?:filename|name)\)\s*\+\s*)(['"])\.png['"]`)

// patchEngineLoader switches the '.png' suffix to '.avif' in loader patterns.
func patchEngineLoader(src string) (string, bool) {
	out := loaderRe.ReplaceAllString(src, `${1}${2}.avif${2}`)
	return out, out != src
}

// collectAVIFNames returns the set of image base names (without extension)
// that exist as .avif files under img/, mapped to true.
func collectAVIFNames(imgDir string) (map[string]bool, error) {
	names := map[string]bool{}
	err := filepath.WalkDir(imgDir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			if os.IsNotExist(err) {
				return nil
			}
			return err
		}
		if d.Type().IsRegular() && strings.EqualFold(filepath.Ext(path), ".avif") {
			names[strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))] = true
		}
		return nil
	})
	if os.IsNotExist(err) {
		return names, nil // no img dir: nothing to rewrite
	}
	return names, err
}

// collectTargets lists files to rewrite: js/**/*.js, data/**/*.json, index.html.
func collectTargets(root string) []string {
	var out []string
	for _, sub := range []string{"js", "data"} {
		_ = filepath.WalkDir(filepath.Join(root, sub), func(path string, d fs.DirEntry, err error) error {
			if err == nil && d.Type().IsRegular() {
				e := strings.ToLower(filepath.Ext(path))
				if e == ".js" || e == ".json" {
					out = append(out, path)
				}
			}
			return nil
		})
	}
	if f := filepath.Join(root, "index.html"); fileExists(f) {
		out = append(out, f)
	}
	sort.Strings(out)
	return out
}

// rewriteLiterals replaces Name.(png|jpg|jpeg) with Name.avif for every Name
// present in names. Names are treated as whole tokens (delimited by quotes,
// whitespace or punctuation) and matched case-insensitively to survive games
// authored on Windows.
func rewriteLiterals(src string, names map[string]bool) (string, int) {
	if len(names) == 0 {
		return src, 0
	}
	// Build one big alternation of quoted names, longest first.
	list := make([]string, 0, len(names))
	for n := range names {
		list = append(list, n)
	}
	sort.Slice(list, func(i, j int) bool { return len(list[i]) > len(list[j]) })
	var sb strings.Builder
	sb.WriteString(`(?i)(["'/=,(\s:])(`)
	for i, n := range list {
		if i > 0 {
			sb.WriteString("|")
		}
		sb.WriteString(regexp.QuoteMeta(n))
	}
	sb.WriteString(`)\.(png|jpe?g)(["'\s)\]},;:]|$)`)

	re := regexp.MustCompile(sb.String())
	count := 0
	out := re.ReplaceAllStringFunc(src, func(m string) string {
		count++
		// m = prefix(1 char) + Name + .ext + optional trailing delimiter
		rest := m[1:]
		dot := strings.LastIndex(rest, ".")
		extLen := 4 // ".png" / ".jpg"
		if strings.HasPrefix(rest[dot:], ".jpeg") {
			extLen = 5
		}
		name := rest[:dot]
		trail := ""
		if dot+extLen < len(rest) { // a trailing delimiter char was consumed
			trail = rest[dot+extLen:]
		}
		return m[:1] + name + ".avif" + trail
	})
	return out, count
}

// scanRemaining reports leftover .png/.jpg string literals in JS (excluding
// obvious comments) so the user can review unusual plugins.
func scanRemaining(root string) []string {
	var out []string
	_ = filepath.WalkDir(filepath.Join(root, "js"), func(path string, d fs.DirEntry, err error) error {
		if err != nil || !d.Type().IsRegular() || strings.ToLower(filepath.Ext(path)) != ".js" {
			return nil
		}
		b, err := os.ReadFile(path)
		if err != nil {
			return nil
		}
		for i, line := range strings.Split(string(b), "\n") {
			trimmed := strings.TrimSpace(line)
			if strings.HasPrefix(trimmed, "*") || strings.HasPrefix(trimmed, "//") || strings.HasPrefix(trimmed, "/*") {
				continue
			}
			if strings.Contains(line, ".png") || strings.Contains(line, ".jpg") {
				out = append(out, fmt.Sprintf("%s:%d: %s", rel(path, root), i+1, strings.TrimSpace(line)))
			}
		}
		return nil
	})
	if len(out) > 40 {
		out = append(out[:40], fmt.Sprintf("... y %d más", len(out)-40))
	}
	return out
}

func fileExists(p string) bool {
	st, err := os.Stat(p)
	return err == nil && st.Mode().IsRegular()
}

func rel(p, root string) string {
	r, err := filepath.Rel(root, p)
	if err != nil {
		return p
	}
	return filepath.ToSlash(r)
}
