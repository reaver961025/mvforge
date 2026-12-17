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
//
// v0.14 — audio formats: RPG Maker MV references audio by NAME without
// extension (data/*.json) and appends the extension at runtime
// (AudioManager.audioFileExt → '.ogg' on desktop webviews, '.m4a' when the
// webview cannot play OGG); it NEVER requests .mp3/.wav. So a referenced
// Theme1.m4a/Theme1.mp3 next to a Theme1.ogg is dead weight the old audit
// kept (the base name "Theme1" was referenced). With AudioKeepExts set, a
// referenced audio file whose extension the engine will not request becomes
// a candidate — unless the corpus references it WITH the explicit extension
// (a plugin loading audio/se/X.wav directly), in which case it is kept.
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
	Candidates []string `json:"candidates"`
	// FreedBytes is the total size of the candidates.
	FreedBytes int64 `json:"freed_bytes"`
	// Scanned counts the asset files examined.
	Scanned int `json:"scanned"`
	// Referenced counts assets found in the corpus.
	Referenced int `json:"referenced"`
	// CorpusBytes is the size of the scanned reference text.
	CorpusBytes int64 `json:"corpus_bytes"`
	// AudioDead (v0.14): referenced-by-name audio files whose extension is
	// NOT in Options.AudioKeepExts — the engine will request another
	// extension at runtime, so these never play and are pruned. They also
	// appear in Candidates; the split exists so callers can warn the user.
	// Empty when AudioKeepExts is unset.
	AudioDead []string `json:"audio_dead,omitempty"`
}

// Options configures the audit.
type Options struct {
	// KeepSystemImg keeps every file under img/system (engine hardcodes
	// Window/IconSet/Loading/GameOver/Balloon/...). Default true.
	KeepSystemImg bool
	// KeepGlobs are filepath.Match patterns relative to the root that are
	// always kept ("img/ui/**" style is supported via ** fallback to *).
	KeepGlobs []string
	// AudioKeepExts (v0.14): audio extensions the target release will ever
	// request (".ogg" on desktop; add ".m4a" for web builds that may run on
	// Safari). Referenced audio in any OTHER extension is a prune candidate
	// (the engine cannot load it on that target). nil/empty = classic
	// behavior (every referenced audio file survives).
	AudioKeepExts []string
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

	// Dynamic name prefixes: legacy plugins compose asset names at runtime
	// (Basilisk.js: ImageManager.loadBitmap('img/pictures/', 'eyes_' + i)).
	// The literal never appears whole in the corpus, so those assets would be
	// pruned and the game would die on "Failed to load: eyes_1". Scan the JS
	// half of the corpus for '"literal" + var' patterns feeding the
	// ImageManager/Bitmap loaders and keep every asset sharing a prefix.
	prefixes := dynamicPrefixes(corpus)
	for _, a := range assets {
		base := strings.TrimSuffix(filepath.Base(a), filepath.Ext(a))
		if used[base] {
			continue
		}
		for _, p := range prefixes {
			if len(p) >= 3 && strings.HasPrefix(base, p) {
				used[base] = true
				break
			}
		}
	}

	lowerCorpus := strings.ToLower(corpus)
	for _, a := range assets {
		base := strings.TrimSuffix(filepath.Base(a), filepath.Ext(a))
		rel := relTo(root, a)
		if o.keepByRule(rel) {
			rep.Referenced++
			continue
		}
		ext := strings.ToLower(filepath.Ext(a))
		if len(o.AudioKeepExts) > 0 && strings.HasPrefix(rel, "audio/") && !extIn(o.AudioKeepExts, ext) {
			if used[base] && !strings.Contains(lowerCorpus, strings.ToLower(base+ext)) {
				// referenciado por nombre, pero el motor pedirá otra extensión:
				// en el release destino jamás sonará → candidato (reportado aparte)
				rep.AudioDead = append(rep.AudioDead, rel)
			} else if used[base] {
				// un plugin lo carga con extensión explícita: se conserva
				rep.Referenced++
				continue
			}
		} else if used[base] {
			rep.Referenced++
			continue
		}
		if st, err := os.Stat(a); err == nil {
			rep.FreedBytes += st.Size()
		}
		rep.Candidates = append(rep.Candidates, rel)
	}
	sort.Strings(rep.Candidates)
	sort.Strings(rep.AudioDead)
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
// case-insensitive). The corpus is lowercased once and names are matched as
// case-sensitive literal alternations, which RE2 compiles into a fast
// linear-time automaton (case-insensitive (?i) matching over tens of MB of
// JSON is orders of magnitude slower).
func matchNames(corpus string, names map[string][]string) map[string]bool {
	list := make([]string, 0, len(names))
	lowerOf := map[string]string{}      // lowered -> smallest original
	collisions := map[string][]string{} // lowered -> all originals
	for n := range names {
		if n == "" {
			continue
		}
		ln := strings.ToLower(n)
		if _, ok := lowerOf[ln]; !ok || n < lowerOf[ln] {
			lowerOf[ln] = n
		}
		collisions[ln] = append(collisions[ln], n)
		list = append(list, ln)
	}
	if len(list) == 0 {
		return nil
	}
	sort.Strings(list) // deterministic

	lowerCorpus := strings.ToLower(corpus)
	used := matchLiterals(lowerCorpus, list, lowerOf)
	// Case-collision fix (v0.12.6): two assets differing only in case
	// (img/titles1/WorldMap.png vs img/pictures/worldMap.png) lower to the
	// same key; the lowered→original map kept only one, so the other was
	// pruned even though its name does appear in the corpus. When a lowered
	// name matches, mark EVERY asset sharing it as used.
	for ln, origs := range collisions {
		if len(origs) > 1 && used[lowerOf[ln]] {
			for _, o := range origs {
				used[o] = true
			}
		}
	}
	return used
}

// matchLiterals runs the (possibly huge) literal alternation over corpus.
// Go RE2 alternation is leftmost-FIRST: at a given position the FIRST
// alternative that matches wins, so a short name sorted before a longer
// one would swallow its occurrence ("battle" eating "battle1") and mark
// the longer asset unused. Sorting longest-first makes the longest literal
// win; occurrences still overlapped by an even longer literal are then
// recovered with direct per-name Contains.
func matchLiterals(lowerCorpus string, list []string, lowerOf map[string]string) map[string]bool {
	sorted := make([]string, len(list))
	copy(sorted, list)
	sort.Slice(sorted, func(i, j int) bool {
		if len(sorted[i]) != len(sorted[j]) {
			return len(sorted[i]) > len(sorted[j])
		}
		return sorted[i] < sorted[j]
	})
	var sb strings.Builder
	for i, n := range sorted {
		if i > 0 {
			sb.WriteString("|")
		}
		sb.WriteString(regexp.QuoteMeta(n))
	}
	re, err := regexp.Compile(sb.String())
	if err != nil {
		// fallback: one-by-one Contains (slow but correct)
		used := map[string]bool{}
		for _, n := range sorted {
			if strings.Contains(lowerCorpus, n) {
				used[lowerOf[n]] = true
			}
		}
		return used
	}
	used := map[string]bool{}
	for _, m := range re.FindAllString(lowerCorpus, -1) {
		if n, ok := lowerOf[m]; ok {
			used[n] = true
		}
	}
	// recovery: every occurrence of a name can be overlapped by a strictly
	// longer literal; verify the remaining ones with direct Contains
	for _, n := range sorted {
		if orig := lowerOf[n]; !used[orig] && strings.Contains(lowerCorpus, n) {
			used[orig] = true
		}
	}
	return used
}

func relTo(root, p string) string {
	r, err := filepath.Rel(root, p)
	if err != nil {
		return p
	}
	return filepath.ToSlash(r)
}

func extIn(exts []string, ext string) bool {
	for _, e := range exts {
		if strings.EqualFold(e, ext) {
			return true
		}
	}
	return false
}

// Summary renders a short human-readable summary.
func (r *Report) Summary() string {
	s := fmt.Sprintf("assets: %d escaneados, %d referenciados, %d candidatos a borrar (%.1f MB)",
		r.Scanned, r.Referenced, len(r.Candidates), float64(r.FreedBytes)/1048576)
	if len(r.AudioDead) > 0 {
		s += fmt.Sprintf(" — %d de audio referenciado en formato que el motor no carga (ver avisos)", len(r.AudioDead))
	}
	return s
}

// dynPrefixRe matches JS string-concatenation heads that feed image loaders:
//
//	ImageManager.loadBitmap('img/pictures/', 'eyes_' + i, ...)
//	ImageManager.loadPicture('pfx' + n)
//
// Only literals of 3+ chars are kept: shorter heads would over-keep (every
// name starting with a 1-2 char prefix survives the prune).
var dynPrefixRe = regexp.MustCompile(`(?:"([A-Za-z0-9_ %!$.\-]{3,})"|'([A-Za-z0-9_ %!$.\-]{3,})')\s*\+\s*[A-Za-z_(]`)

// dynamicPrefixes extracts those prefix literals from the corpus and returns
// the unique set (deduplicated, sorted).
func dynamicPrefixes(corpus string) []string {
	seen := map[string]bool{}
	for _, m := range dynPrefixRe.FindAllStringSubmatch(corpus, -1) {
		lit := m[1]
		if lit == "" {
			lit = m[2]
		}
		if len(lit) >= 3 {
			seen[lit] = true
		}
	}
	out := make([]string, 0, len(seen))
	for p := range seen {
		out = append(out, p)
	}
	sort.Strings(out)
	return out
}
