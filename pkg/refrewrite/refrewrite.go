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

	// 1) engine patches on the js file that holds the loader: MV names it
	// rpg_managers.js, MZ rmmz_managers.js (the step-2 scan below patches
	// plugin copies in every other file).
	engineFiles := []string{
		filepath.Join(root, "js", "rpg_managers.js"),
		filepath.Join(root, "js", "rmmz_managers.js"),
	}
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

	// 2) literal rewrites across js/, data/ and index.html.
	rw := newLiteralRewriter(names)
	targets := collectTargets(root)
	for _, f := range targets {
		b, err := os.ReadFile(f)
		if err != nil {
			return nil, err
		}
		src := string(b)
		out, n := rw.rewrite(src)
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

	// 2b) audio literals: "Name.wav" → "Name.ogg" for names the audio step
	// already converted (the .ogg exists and the .wav is gone). Unconverted
	// names are left intact so a project without the audio step keeps its
	// .wav references working.
	if err := rewriteAudioLiterals(root, st); err != nil {
		return nil, err
	}

	// 3) informational scan of leftovers
	st.RemainingRefs = scanRemaining(root)
	sort.Strings(st.EnginePatches)
	return st, nil
}

// loaderRe matches "folder + encodeURIComponent(filename) + '.png'" — the
// three standard MV entry points (loadBitmap, reserveBitmap, requestBitmap)
// and plugin copies of that pattern. The MZ core (rmmz_managers.js) builds
// the URL with Utils.encodeURI(filename) + ".png" instead — both shapes are
// covered. Both quote styles are covered.
var loaderRe = regexp.MustCompile(`((?:encodeURIComponent|Utils\.encodeURI)\((?:filename|name)\)\s*\+\s*)(['"])\.png['"]`)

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
// rewriteLiteralsRegex is the retired regex implementation, kept ONLY as the
// test oracle that the literalRewriter must match exactly (see
// refrewrite_test.go).
func rewriteLiteralsRegex(src string, names map[string]bool) (string, int) {
	if len(names) == 0 {
		return src, 0
	}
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
		// submatches: 1=prefix, 2=name, 3=ext, 4=trailer ("" when $ matched)
		g := re.FindStringSubmatch(m)
		return g[1] + g[2] + ".avif" + g[4]
	})
	return out, count
}

// literalRewriter rewrites Name.(png|jpg|jpeg) → Name.avif without regex.
// The previous implementation built one giant regex with an alternation per
// AVIF name (thousands on big games): RE2 matching cost grows with the regex
// program size, so rewriting a real project took many minutes of CPU. This
// scanner instead looks for the rare extension occurrences and validates the
// preceding name against the known base names — linear in the file size.
//
// Delimiters mirror the semantics of the retired regex:
//
//	(?i)(["'/=,(\s:])(NAME)\.(png|jpe?g)(["'\s)\]},;:]|$)
//
// Case-insensitivity is ASCII-only (RPG Maker asset names are ASCII; the old
// regex folded Unicode too, an irrelevant difference in practice).
type literalRewriter struct {
	names       map[string]bool // ascii-lowered base names
	maxName     int             // longest name (bytes): caps the prefix back-scan
	exts        []string        // source extensions, longest-first
	replacement string          // destination extension (".avif" / ".ogg")
}

func newLiteralRewriter(names map[string]bool) *literalRewriter {
	return newExtRewriter(names, imageExts, ".avif")
}

// newExtRewriter builds a literal rewriter for a given source-extension set
// and replacement suffix (used by the image and the audio passes).
func newExtRewriter(names map[string]bool, exts []string, replacement string) *literalRewriter {
	low := make(map[string]bool, len(names))
	max := 0
	for n := range names {
		low[asciiLower(n)] = true
		if len(n) > max {
			max = len(n)
		}
	}
	return &literalRewriter{names: low, maxName: max, exts: exts, replacement: replacement}
}

// imageExts longest-first so that ".jpeg" wins the tie with ".jpg" at the same dot.
var imageExts = []string{".jpeg", ".png", ".jpg"}

// audioExts is the audio source extension set: only .wav (uncompressed PCM).
// .m4a is already compressed (AAC) and is left untouched.
var audioExts = []string{".wav"}

func isPrefixDelim(c byte) bool {
	switch c {
	case '"', '\'', '/', '=', ',', '(', ':':
		return true
	}
	return isSpaceByte(c)
}

func isTrailerDelim(c byte) bool {
	switch c {
	case '"', '\'', ')', ']', '}', ',', ';', ':':
		return true
	}
	return isSpaceByte(c)
}

func isSpaceByte(c byte) bool {
	switch c {
	case ' ', '\t', '\n', '\v', '\f', '\r':
		return true
	}
	return false
}

func asciiLower(s string) string {
	has := false
	for i := 0; i < len(s); i++ {
		if s[i] >= 'A' && s[i] <= 'Z' {
			has = true
			break
		}
	}
	if !has {
		return s
	}
	b := []byte(s)
	for i, c := range b {
		if c >= 'A' && c <= 'Z' {
			b[i] = c + 32
		}
	}
	return string(b)
}

// rewrite returns src with every matching literal rewritten and the count.
func (rw *literalRewriter) rewrite(src string) (string, int) {
	if rw == nil || len(rw.names) == 0 {
		return src, 0
	}
	low := asciiLower(src)
	count := 0
	var out []byte
	pos := 0
	i := 0
	for i < len(low) {
		// next extension occurrence across all exts (earliest position,
		// longest wins on ties)
		dot, extLen := -1, 0
		for _, e := range rw.exts {
			if j := strings.Index(low[i:], e); j >= 0 {
				if dot == -1 || i+j < dot {
					dot, extLen = i+j, len(e)
				}
			}
		}
		if dot == -1 {
			break
		}
		extEnd := dot + extLen
		matched := false
		// The retired regex required a prefix delimiter immediately before
		// the name and picked the leftmost start whose name is in the set.
		// Names may contain delimiter chars themselves (e.g. "bg forest 2"),
		// so walk back over every delimiter within maxName bytes and take
		// the furthest-back one whose candidate name matches.
		start := dot - rw.maxName
		if start < 0 {
			start = 0
		}
		// prefix candidates cannot reach into already-consumed text: matches
		// are non-overlapping (the previous match's trailer is gone).
		lo := start - 1
		if pos > lo {
			lo = pos
		}
		for s := dot - 1; s >= lo; s-- {
			if s < 0 {
				break // no prefix delimiter available → no match
			}
			if !isPrefixDelim(low[s]) {
				continue
			}
			name := low[s+1 : dot]
			if name != "" && rw.names[name] {
				if extEnd >= len(low) || isTrailerDelim(low[extEnd]) {
					matched = true
				}
				break
			}
		}
		if !matched {
			i = extEnd
			continue
		}
		// literal ya en la extensión destino (el audio re-escanea .mp3
		// tras reescribir a .mp3): nada que hacer, no cuenta
		if strings.EqualFold(src[dot:extEnd], rw.replacement) {
			i = extEnd
			continue
		}
		count++
		out = append(out, src[pos:dot]...)
		out = append(out, rw.replacement...)
		if extEnd < len(low) && isTrailerDelim(low[extEnd]) {
			out = append(out, src[extEnd]) // preserve the consumed delimiter
			pos = extEnd + 1
		} else {
			pos = extEnd
		}
		i = pos
	}
	out = append(out, src[pos:]...)
	return string(out), count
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

// collectOpusNames returns the audio base names that exist as .ogg under
// audioDir AND no longer exist as .wav — i.e. names the audio conversion
// already completed (or that never had a WAV). Only these are safe to
// rewrite: a project with an unconverted X.wav keeps its .wav references.
func collectOpusNames(audioDir string) (map[string]bool, error) {
	ogg := map[string]bool{}
	wav := map[string]bool{}
	err := filepath.WalkDir(audioDir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			if os.IsNotExist(err) {
				return nil
			}
			return err
		}
		if !d.Type().IsRegular() {
			return nil
		}
		switch strings.ToLower(filepath.Ext(path)) {
		case ".ogg":
			ogg[strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))] = true
		case ".wav":
			wav[strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))] = true
		}
		return nil
	})
	if os.IsNotExist(err) {
		return nil, nil // no audio dir: nothing to rewrite
	}
	if err != nil {
		return nil, err
	}
	names := map[string]bool{}
	for n := range ogg {
		if !wav[n] {
			names[n] = true
		}
	}
	return names, nil
}

// rewriteAudioLiterals applies the .wav → .ogg literal pass across js/,
// data/ and index.html. It reuses the same linear scanner as the image
// pass with the audio extension set.
func rewriteAudioLiterals(root string, st *Stats) error {
	names, err := collectOpusNames(filepath.Join(root, "audio"))
	if err != nil || len(names) == 0 {
		return err
	}
	rw := newExtRewriter(names, audioExts, ".ogg")
	for _, f := range collectTargets(root) {
		b, err := os.ReadFile(f)
		if err != nil {
			return err
		}
		src := string(b)
		out, n := rw.rewrite(src)
		if out != src {
			if err := os.WriteFile(f, []byte(out), 0o644); err != nil {
				return err
			}
			st.FilesChanged++
		}
		st.Replacements += n
	}
	return nil
}

// RewriteAudio adapts the engine's audio logic and the audio literals to a
// release whose audio files ended in a given extension (v0.14: the audio
// stage transcodes to opus/vorbis —".ogg"—, mp3 —".mp3"— or aac —".m4a"—).
//
//  1. Engine patch: AudioManager.audioFileExt picks '.ogg' or '.m4a' at
//     runtime from the webview's codec support; with a final format pinned
//     by the build both literals are rewritten to the target extension so
//     the engine always requests files that exist.
//  2. Literal rewrites: any quoted "Name.<audio ext>" whose Name exists as a
//     converted target-ext file (and no longer as any other audio extension)
//     is rewritten to "Name.<target ext>", covering plugin parameters with
//     explicit extensions.
//
// It is idempotent and only touches js/, data/ and index.html text.
func RewriteAudio(root string, targetExt string) (*Stats, error) {
	st := &Stats{}
	if targetExt == "" {
		targetExt = ".ogg"
	}
	targetExt = strings.ToLower(targetExt)
	if !strings.HasPrefix(targetExt, ".") {
		targetExt = "." + targetExt
	}

	// 1) engine patch: force audioFileExt to the release extension.
	nPatched, err := patchAudioFileExt(root, targetExt)
	if err != nil {
		return nil, err
	}
	if nPatched > 0 {
		st.FilesChanged += nPatched
		st.EnginePatches = append(st.EnginePatches,
			fmt.Sprintf("AudioManager.audioFileExt ahora devuelve %q", targetExt))
	}

	// 2) audio literals: Name.<src-ext> → Name.<targetExt> para los nombres
	// ya convertidos (existe el fichero destino y ya no existe ningún otro
	// formato del mismo nombre).
	names, err := collectConvertedAudioNames(filepath.Join(root, "audio"), targetExt)
	if err != nil || len(names) == 0 {
		return st, nil
	}
	rw := newExtRewriter(names, audioRewriteExts, targetExt)
	for _, f := range collectTargets(root) {
		b, err := os.ReadFile(f)
		if err != nil {
			return nil, err
		}
		src := string(b)
		out, n := rw.rewrite(src)
		if out != src {
			if err := os.WriteFile(f, []byte(out), 0o644); err != nil {
				return nil, err
			}
			st.FilesChanged++
		}
		st.Replacements += n
	}
	return st, nil
}

// audioRewriteExts are the literal source extensions scanned by the audio
// pass (longest-first where prefixes collide, mirroring imageExts).
var audioRewriteExts = []string{".aiff", ".aif", ".flac", ".m4a", ".mp3", ".wav", ".aac", ".opus", ".ogg"}

// audioFileExtWindow bounds the engine-patch window: the occurrence of
// "audioFileExt" plus up to 300 bytes of the function body after it (the
// whole MV implementation fits in ~160 bytes). A literal belonging to an
// unrelated function sitting right after audioFileExt could fall inside
// the window — accepted trade-off for not needing a JS parser.
var audioFileExtWindow = regexp.MustCompile(`(?si)audiofileext.{0,300}`)

var quotedOggM4aRe = regexp.MustCompile(`(['"])\.(?:ogg|m4a)(['"])`)

// patchAudioFileExt rewrites the quoted '.ogg'/'.m4a' literals following
// every "audioFileExt" occurrence across js/ to targetExt. Returns the number
// of files changed.
func patchAudioFileExt(root string, targetExt string) (int, error) {
	var files []string
	_ = filepath.WalkDir(filepath.Join(root, "js"), func(path string, d fs.DirEntry, err error) error {
		if err == nil && d.Type().IsRegular() && strings.ToLower(filepath.Ext(path)) == ".js" {
			files = append(files, path)
		}
		return nil
	})
	changed := 0
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			continue
		}
		src := string(b)
		out, n := patchAudioFileExtString(src, targetExt)
		if n > 0 && out != src {
			if err := os.WriteFile(f, []byte(out), 0o644); err != nil {
				return changed, err
			}
			changed++
		}
	}
	return changed, nil
}

func patchAudioFileExtString(src, targetExt string) (string, int) {
	n := 0
	out := audioFileExtWindow.ReplaceAllStringFunc(src, func(m string) string {
		nm := quotedOggM4aRe.ReplaceAllString(m, "$1"+targetExt+"$2")
		if nm != m {
			n += len(quotedOggM4aRe.FindAllString(m, -1))
		}
		return nm
	})
	return out, n
}

// collectConvertedAudioNames returns the audio base names that exist as the
// target extension AND have no file in any other audio extension — i.e.
// names whose references must be pointing at the target file. A name with a
// surviving source-format file keeps its literals working as-is.
func collectConvertedAudioNames(audioDir string, targetExt string) (map[string]bool, error) {
	converted := map[string]bool{}
	conflict := map[string]bool{}
	err := filepath.WalkDir(audioDir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			if os.IsNotExist(err) {
				return nil
			}
			return err
		}
		if !d.Type().IsRegular() {
			return nil
		}
		ext := strings.ToLower(filepath.Ext(path))
		if !extInList(audioRewriteExts, ext) {
			return nil
		}
		base := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
		if ext == targetExt {
			converted[base] = true
		} else {
			conflict[base] = true
		}
		return nil
	})
	if os.IsNotExist(err) {
		return nil, nil // no audio dir: nothing to rewrite
	}
	if err != nil {
		return nil, err
	}
	for b := range conflict {
		delete(converted, b)
	}
	return converted, nil
}

func extInList(exts []string, ext string) bool {
	for _, e := range exts {
		if strings.EqualFold(e, ext) {
			return true
		}
	}
	return false
}

func rel(p, root string) string {
	r, err := filepath.Rel(root, p)
	if err != nil {
		return p
	}
	return filepath.ToSlash(r)
}
