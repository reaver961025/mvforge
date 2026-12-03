// Package assetaudit finds game assets (images, audio) that are never
// referenced by the game data or scripts, so they can be pruned from a
// release. RPG Maker MV projects typically ship the whole default RTP even
// when a game only uses a fraction of it.
//
// Safety model: a file is considered USED when its base name (without
// extension) appears anywhere in the "reference corpus" — every data/*.json
// value, every js/**/*.js and index.html text. Substring matching catches
// data references ("Event2"), plugin parameters with or without extension,
// and dynamically composed names. img/system can be kept wholesale because
// the engine hardcodes several of its files. Nothing is deleted in the
// source project: pruning applies to the staged release copy.
package assetaudit

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

// Report is the audit outcome.
type Report struct {
	// Candidates are paths (relative to the game root) that appear unused.
	Candidates []string
	// FreedBytes is the total size of the candidates.
	FreedBytes int64
	// Scanned counts the asset files examined.
	Scanned int
	// Referenced counts assets found in the corpus.
	Referenced int
	// CorpusBytes is the size of the scanned reference text.
	CorpusBytes int64
}

// Options configures the audit.
type Options struct {
	// KeepSystemImg keeps every file under img/system (engine hardcodes
	// Window/IconSet/Loading/GameOver/Balloon/...). Default true.
	KeepSystemImg bool
	// KeepGlobs are filepath.Match patterns relative to the root that are
	// always kept ("img/ui/**" style is supported via ** fallback to *).
	KeepGlobs []string
}

// Audit scans root and returns the unused-file report. It never deletes.
func Audit(root string, o Options) (*Report, error) {
	corpus, nBytes, err := buildCorpus(root)
	if err != nil {
		return nil, err
	}
	rep := &Report{CorpusBytes: nBytes}

	assets := collectAssets(root)
	rep.Scanned = len(assets)

	// Build the name -> files index.
	names := map[string][]string{}
	for _, a := range assets {
		base := strings.TrimSuffix(filepath.Base(a), filepath.Ext(a))
		names[base] = append(names[base], a)
	}
	if len(names) == 0 {
		return rep, nil
	}

	used := matchNames(corpus, names)

	for _, a := range assets {
		base := strings.TrimSuffix(filepath.Base(a), filepath.Ext(a))
		rel := relTo(root, a)
		if used[base] || o.keepByRule(rel) {
			rep.Referenced++
			continue
		}
		if st, err := os.Stat(a); err == nil {
			rep.FreedBytes += st.Size()
		}
		rep.Candidates = append(rep.Candidates, rel)
	}
	sort.Strings(rep.Candidates)
	return rep, nil
}

func (o Options) keepByRule(rel string) bool {
	r := filepath.ToSlash(rel)
	if o.KeepSystemImg && strings.HasPrefix(r, "img/system/") {
		return true
	}
	for _, g := range o.KeepGlobs {
		g = filepath.ToSlash(g)
		if ok, _ := filepath.Match(g, r); ok {
			return true
		}
		if strings.HasSuffix(g, "/**") {
			prefix := strings.TrimSuffix(g, "**")
			if strings.HasPrefix(r, prefix) {
				return true
			}
		}
	}
	return false
}

// Prune deletes the report candidates under root. It returns the number of
// files removed and any error.
func Prune(root string, rep *Report) (int, error) {
	n := 0
	for _, rel := range rep.Candidates {
		p := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.Remove(p); err != nil {
			if os.IsNotExist(err) {
				continue
			}
			return n, err
		}
		n++
	}
	// Remove now-empty directories (bottom-up, best effort).
	removeEmptyDirs(filepath.Join(root, "img"))
	removeEmptyDirs(filepath.Join(root, "audio"))
	return n, nil
}

func removeEmptyDirs(root string) {
	var dirs []string
	_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err == nil && d.IsDir() {
			dirs = append(dirs, p)
		}
		return nil
	})
	// deepest first
	sort.Sort(sort.Reverse(sort.StringSlice(dirs)))
	for _, d := range dirs {
		_ = os.Remove(d) // only succeeds when empty
	}
}

// buildCorpus concatenates data/*.json, js/**.js and index.html.
func buildCorpus(root string) (string, int64, error) {
	var sb strings.Builder
	add := func(p string) {
		b, err := os.ReadFile(p)
		if err == nil {
			sb.Write(b)
			sb.WriteByte('\n')
		}
	}
	_ = filepath.WalkDir(filepath.Join(root, "data"), func(p string, d fs.DirEntry, err error) error {
		if err == nil && d.Type().IsRegular() && strings.EqualFold(filepath.Ext(p), ".json") {
			add(p)
		}
		return nil
	})
	_ = filepath.WalkDir(filepath.Join(root, "js"), func(p string, d fs.DirEntry, err error) error {
		if err == nil && d.Type().IsRegular() && strings.EqualFold(filepath.Ext(p), ".js") {
			add(p)
		}
		return nil
	})
	add(filepath.Join(root, "index.html"))
	return sb.String(), int64(sb.Len()), nil
}

// collectAssets lists img/ and audio/ files (any extension).
func collectAssets(root string) []string {
	var out []string
	for _, dir := range []string{"img", "audio"} {
		_ = filepath.WalkDir(filepath.Join(root, dir), func(p string, d fs.DirEntry, err error) error {
			if err == nil && d.Type().IsRegular() && filepath.Ext(p) != "" {
				out = append(out, p)
			}
			return nil
		})
	}
	sort.Strings(out)
	return out
}

// matchNames returns which base names appear in the corpus (substring match,
// case-insensitive). Names are sorted longest-first so longer names win when
// one is a prefix of another (irrelevant for membership but deterministic).
func matchNames(corpus string, names map[string][]string) map[string]bool {
	list := make([]string, 0, len(names))
	for n := range names {
		if n == "" {
			continue
		}
		list = append(list, n)
	}
	if len(list) == 0 {
		return nil
	}
	sort.Slice(list, func(i, j int) bool { return len(list[i]) > len(list[j]) })

	var sb strings.Builder
	sb.WriteString(`(?i)`)
	for i, n := range list {
		if i > 0 {
			sb.WriteString("|")
		}
		sb.WriteString(regexp.QuoteMeta(n))
	}
	// Huge alternations compile fine in RE2; guard anyway.
	re, err := regexp.Compile(sb.String())
	if err != nil {
		// fallback: one-by-one Contains
		used := map[string]bool{}
		lower := strings.ToLower(corpus)
		for _, n := range list {
			if strings.Contains(lower, strings.ToLower(n)) {
				used[n] = true
			}
		}
		return used
	}
	used := map[string]bool{}
	for _, m := range re.FindAllString(corpus, -1) {
		used[m] = true
	}
	// FindAllString returns the matched text; map it back case-insensitively.
	// (The alternation is over exact names, so a (?i) match of "iconset"
	// corresponds to the name "IconSet".) Rebuild via lower-cased lookup:
	lower := map[string]string{}
	for _, n := range list {
		lower[strings.ToLower(n)] = n
	}
	out := map[string]bool{}
	for m := range used {
		if n, ok := lower[strings.ToLower(m)]; ok {
			out[n] = true
		}
	}
	return out
}

func relTo(root, p string) string {
	r, err := filepath.Rel(root, p)
	if err != nil {
		return p
	}
	return filepath.ToSlash(r)
}

// Summary renders a short human-readable summary.
func (r *Report) Summary() string {
	return fmt.Sprintf("assets: %d escaneados, %d referenciados, %d candidatos a borrar (%.1f MB)",
		r.Scanned, r.Referenced, len(r.Candidates), float64(r.FreedBytes)/1048576)
}
