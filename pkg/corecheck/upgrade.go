package corecheck

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

// UpgradeOptions configures a core transplant.
type UpgradeOptions struct {
	// Source is a directory holding the updated core: either a full MV
	// project (its index.html drives the script list) or a bare folder with
	// js/ (all js/rpg_*.js and js/libs/*.js are taken).
	Source string
	// Target is the MV project whose core is replaced (a staging copy —
	// never the project the user edits).
	Target string
}

// UpgradeReport summarizes a core transplant.
type UpgradeReport struct {
	CoreFrom string   `json:"core_from"` // RPGMAKER_VERSION in target before
	CoreTo   string   `json:"core_to"`   // …in source (after)
	PixiFrom string   `json:"pixi_from"`
	PixiTo   string   `json:"pixi_to"`
	Files    int      `json:"files"` // engine files written
	Added    []string `json:"added"` // script srcs now in index.html that were not before
	Removed  []string `json:"removed"`
	Text     string   `json:"text"` // one-line summary for JSON consumers
}

// Summary renders the one-line report.
func (r *UpgradeReport) Summary() string { return r.Text }

// scriptRe extracts the src of every script tag.
var scriptRe = regexp.MustCompile(`<script[^>]+src=["']([^"']+)["']`)

// engineSrc matches the engine scripts a core upgrade owns (everything under
// js/rpg_*.js or js/libs/); plugins.js (project glue) and main.js (entry
// point) are never touched.
func engineSrc(src string) bool {
	return strings.HasPrefix(src, "js/rpg_") || strings.HasPrefix(src, "js/libs/")
}

// Upgrade replaces the engine core of Target with the one from Source and
// rewrites Target's index.html script list to match. Only engine scripts
// (js/rpg_*.js, js/libs/*.js) move; plugins.js and main.js stay as they are.
func Upgrade(o UpgradeOptions) (*UpgradeReport, error) {
	if o.Source == "" || o.Target == "" {
		return nil, fmt.Errorf("core: falta source o target")
	}
	if abs, err := filepath.Abs(o.Source); err == nil {
		if absT, errT := filepath.Abs(o.Target); errT == nil && abs == absT {
			return nil, fmt.Errorf("core: el destino no puede ser la propia fuente")
		}
	}
	src := Detect(o.Source)
	if !src.HasCoreFiles() {
		return nil, fmt.Errorf("core: %s no parece un core de MV (sin js/rpg_*.js ni js/libs/pixi.js)", o.Source)
	}
	if _, err := os.Stat(filepath.Join(o.Target, "index.html")); err != nil {
		return nil, fmt.Errorf("core: el destino %s no es un proyecto MV (sin index.html)", o.Target)
	}
	before := Detect(o.Target)

	// script list: from the source's index.html when it has one, otherwise
	// every engine file found under the source's js/.
	var scripts []string
	old := map[string]bool{}
	if sb, err := os.ReadFile(filepath.Join(o.Source, "index.html")); err == nil {
		for _, m := range scriptRe.FindAllStringSubmatch(string(sb), -1) {
			if engineSrc(m[1]) {
				scripts = append(scripts, m[1])
			}
		}
	}
	if len(scripts) == 0 {
		rpg, _ := filepath.Glob(filepath.Join(o.Source, "js", "rpg_*.js"))
		libs, _ := filepath.Glob(filepath.Join(o.Source, "js", "libs", "*.js"))
		for _, p := range append(rpg, libs...) {
			rel, err := filepath.Rel(o.Source, p)
			if err == nil {
				scripts = append(scripts, filepath.ToSlash(rel))
			}
		}
		sort.Strings(scripts)
	}
	if len(scripts) == 0 {
		return nil, fmt.Errorf("core: la fuente %s no aporta scripts de motor", o.Source)
	}

	rep := &UpgradeReport{
		CoreFrom: before.RpgMakerVersion, CoreTo: src.RpgMakerVersion,
		PixiFrom: before.PixiVersion, PixiTo: src.PixiVersion,
	}

	// read every referenced engine file first: a missing one aborts the
	// upgrade without leaving the target half-transplanted
	payload := make(map[string][]byte, len(scripts))
	for _, s := range scripts {
		data, err := os.ReadFile(filepath.Join(o.Source, filepath.FromSlash(s)))
		if err != nil {
			return nil, fmt.Errorf("core: leyendo %s: %w", s, err)
		}
		payload[s] = data
		old[s] = true
	}
	for _, s := range scripts {
		dst := filepath.Join(o.Target, filepath.FromSlash(s))
		if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
			return nil, err
		}
		if err := os.WriteFile(dst, payload[s], 0o644); err != nil {
			return nil, fmt.Errorf("core: escribiendo %s: %w", s, err)
		}
		rep.Files++
	}

	// rewrite index.html: drop the old engine tags, insert the new list
	// where the first old tag stood (or before </body> on minimal pages).
	indexPath := filepath.Join(o.Target, "index.html")
	hb, err := os.ReadFile(indexPath)
	if err != nil {
		return nil, err
	}
	html := string(hb)
	tagOf := map[string]string{} // src -> original tag text
	locs := scriptRe.FindAllStringSubmatchIndex(html, -1)
	var cut [][2]int // spans of engine tags to remove
	var insertAt = -1
	for _, l := range locs {
		srcPath := html[l[2]:l[3]]
		if !engineSrc(srcPath) {
			continue
		}
		// l[0] ya es el '<script' de esta etiqueta; el '>' de cierre es el
		// primero tras el match ([^>]+ no puede contenerlo).
		end := strings.Index(html[l[0]:], ">")
		if end < 0 {
			continue
		}
		end += l[0] + 1
		cut = append(cut, [2]int{l[0], end})
		tagOf[srcPath] = html[l[0]:end]
		if insertAt < 0 {
			insertAt = l[0]
		}
		if !old[srcPath] && !contains(rep.Removed, srcPath) {
			rep.Removed = append(rep.Removed, srcPath)
		}
	}
	for _, s := range scripts {
		if tagOf[s] == "" && !contains(rep.Added, s) {
			rep.Added = append(rep.Added, s)
		}
	}
	// remove cut spans (back to front) and insert the new tags
	for i := len(cut) - 1; i >= 0; i-- {
		html = html[:cut[i][0]] + html[cut[i][1]:]
	}
	tags := make([]string, 0, len(scripts))
	for _, s := range scripts {
		if tagOf[s] == "" {
			// script nuevo: sintetiza la etiqueta con el formato estándar
			tagOf[s] = `<script type="text/javascript" src="` + s + `"></script>`
		}
		tags = append(tags, tagOf[s])
	}
	block := "\n    " + strings.Join(tags, "\n    ") + "\n"
	if insertAt < 0 || insertAt > len(html) {
		if idx := strings.LastIndex(html, "</body>"); idx >= 0 {
			insertAt = idx
		} else {
			insertAt = len(html)
		}
		block = block + "    "
	}
	html = html[:insertAt] + block + html[insertAt:]
	if html != string(hb) {
		if err := os.WriteFile(indexPath, []byte(html), 0o644); err != nil {
			return nil, err
		}
	}
	rep.Text = fmt.Sprintf("core %s → pixi %s (%d archivos, +%d/-%d scripts)",
		verOrDash(rep.PixiFrom), verOrDash(rep.PixiTo), rep.Files, len(rep.Added), len(rep.Removed))
	return rep, nil
}

func verOrDash(v string) string {
	if v == "" {
		return "?"
	}
	return v
}

func contains(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}
