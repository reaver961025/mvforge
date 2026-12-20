// Package doctor analyzes an RPG Maker MV/MZ project BEFORE building a
// release and reports everything that affects the outcome: engine file
// integrity, webview/runtime availability, asset size breakdown (AVIF/Opus
// candidates), unused-asset candidates, broken data references and missing
// plugin files.
//
// It is read-only: nothing in the project is modified. The idea follows the
// healthcheck approach of the RPG-MV-Ace community project (Debug_HealthCheck
// verifies the installed CoreScripts), adapted to a pre-build tool: instead
// of diagnosing a running game, mvforge doctor diagnoses what the build
// pipeline is about to process.
package doctor

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/reaver961025/mvforge/pkg/assetaudit"
	"github.com/reaver961025/mvforge/pkg/cefvendor"
	"github.com/reaver961025/mvforge/pkg/engine"
	"github.com/reaver961025/mvforge/pkg/taurinrt"
	"github.com/reaver961025/mvforge/pkg/webviewcheck"
)

// Options configures a diagnostic run.
type Options struct {
	// Platform for the taurin runtime presence check ("linux"|"windows").
	Platform string
	// KeepSystemImg / KeepGlobs mirror the prune configuration so the
	// audit candidates match what the build would prune.
	KeepSystemImg bool
	KeepGlobs     []string
	// AudioKeepExts (v0.14): audio extensions the release keeps; the audit
	// flags referenced audio in other formats as non-loadable candidates,
	// matching the build's audio format purge. nil = classic audit.
	AudioKeepExts []string
}

// EngineInfo describes the CoreScript files.
type EngineInfo struct {
	// Kind: "MV original", "RPG-MV-Ace" or "desconocido".
	Kind string `json:"kind"`
	// Present maps file name (js-relative) to size in bytes.
	Present map[string]int64 `json:"present"`
	// Missing lists expected engine files not found.
	Missing []string `json:"missing"`
	// MixerPlugin reports whether the Ace RPG Mixer plugin is installed.
	MixerPlugin bool `json:"mixer_plugin"`
}

// ExtStat is the count/size of files sharing one extension.
type ExtStat struct {
	Count int   `json:"count"`
	Bytes int64 `json:"bytes"`
}

// ExtStats aggregates files of a tree by extension.
type ExtStats struct {
	ByExt      map[string]*ExtStat `json:"by_ext"`
	Total      int                 `json:"total"`
	TotalBytes int64               `json:"total_bytes"`
}

// Report is the full diagnostic outcome.
type Report struct {
	Project        *engine.Project    `json:"project"`
	Engine         EngineInfo         `json:"engine"`
	Plugins        []string           `json:"plugins"`
	MissingPlugins []string           `json:"missing_plugins"`
	Images         ExtStats           `json:"images"`
	Audio          ExtStats           `json:"audio"`
	Audit          *assetaudit.Report `json:"audit"`
	BrokenRefs     []string           `json:"broken_refs"`
	// WindowsPaths (v0.14.4): JS files that build asset/save paths with
	// Windows separators. The always-on winpaths patch normalizes them at
	// runtime for the target platform; the list documents which plugins
	// depend on it.
	WindowsPaths []string             `json:"windows_paths,omitempty"`
	Webview      *webviewcheck.Result `json:"webview"`
	Runtime      string               `json:"runtime"`
	Warnings     []string             `json:"warnings"`
}

// Verdict classifies the run: "ok", "avisos" or "problemas".
func (r *Report) Verdict() string {
	if len(r.BrokenRefs) > 0 || len(r.MissingPlugins) > 0 || len(r.Engine.Missing) > 0 {
		return "problemas"
	}
	if len(r.Warnings) > 0 {
		return "avisos"
	}
	return "ok"
}

// Run performs every diagnostic over the project. It never modifies it.
func Run(root string, o Options) (*Report, error) {
	proj, err := engine.Detect(root)
	if err != nil {
		return nil, err
	}
	rep := &Report{Project: proj}
	spec := proj.Spec()

	rep.Engine = inspectEngine(proj.Root, spec)
	rep.Plugins = engine.PluginNames(proj.Root)
	rep.MissingPlugins = missingPluginFiles(proj.Root, rep.Plugins)
	rep.Images = extStats(filepath.Join(proj.Root, spec.ImageDir))
	rep.Audio = extStats(filepath.Join(proj.Root, spec.AudioDir))

	rep.Audit, err = assetaudit.Audit(proj.Root, assetaudit.Options{
		Engine:        spec,
		KeepSystemImg: o.KeepSystemImg,
		KeepGlobs:     o.KeepGlobs,
		AudioKeepExts: o.AudioKeepExts,
	})
	if err != nil {
		return nil, err
	}

	rep.BrokenRefs = brokenRefs(proj.Root)
	rep.WindowsPaths = windowsPathFiles(proj.Root)

	wv := webviewcheck.Check()
	rep.Webview = &wv
	parts := []string{}
	if rt, err := taurinrt.FindEngine(o.Platform, taurinrt.EngineWry); err == nil {
		sum, _ := rt.SHA256()
		prefix := ""
		if len(sum) >= 16 {
			prefix = sum[:16]
		}
		parts = append(parts, fmt.Sprintf("wry: %s (sha256 %s…)", rt.ExePath(), prefix))
	} else {
		parts = append(parts, "wry: no vendorizado")
	}
	if rt, err := taurinrt.FindEngine(o.Platform, taurinrt.EngineCef); err == nil {
		parts = append(parts, fmt.Sprintf("cef: %s (Chromium embebido, lanzador oficial CEF)", rt.ExePath()))
	} else {
		parts = append(parts, "cef: no vendorizado (third_party/taurin-bin/<plat>/taurin-cef)")
	}
	if st := cefvendor.Status(o.Platform); st != "" {
		parts = append(parts, "CEF "+st)
	} else {
		parts = append(parts, "CEF: no vendorizado (third_party/cef/packages, scripts/make_cef_packages.sh)")
	}
	rep.Runtime = strings.Join(parts, "; ")

	rep.Warnings = buildWarnings(rep)
	return rep, nil
}

// engineFiles are the CoreScript files an MV game needs under js/.
var engineFiles = []string{
	"js/rpg_core.js", "js/rpg_managers.js", "js/rpg_objects.js",
	"js/rpg_scenes.js", "js/rpg_sprites.js", "js/rpg_windows.js",
	"js/plugins.js", "js/main.js",
}

// engineFilesMZ son los del core de MZ (v0.15).
var engineFilesMZ = []string{
	"js/rmmz_core.js", "js/rmmz_managers.js", "js/rmmz_objects.js",
	"js/rmmz_scenes.js", "js/rmmz_sprites.js", "js/rmmz_windows.js",
	"js/plugins.js", "js/main.js",
}

func inspectEngine(root string, spec *engine.Spec) EngineInfo {
	info := EngineInfo{Kind: "desconocido", Present: map[string]int64{}}
	files := engineFiles
	if spec != nil && spec.ID == engine.MZ {
		files = engineFilesMZ
	}
	for _, rel := range files {
		b, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(rel)))
		if err != nil {
			info.Missing = append(info.Missing, rel)
			continue
		}
		info.Present[rel] = int64(len(b))
		if info.Kind == "desconocido" {
			info.Kind = detectKind(b)
		}
	}
	if st, err := os.Stat(filepath.Join(root, "js", "plugins", "rpg_mixer")); err == nil && st.IsDir() {
		info.MixerPlugin = true
	}
	sort.Strings(info.Missing)
	return info
}

// detectKind identifies the CoreScript distribution from distinctive strings.
// The Ace community CoreScript sets Utils.RPGMAKER_ENGINE = "Pixi v7" and
// ships a repo URL banner; the official ones keep RPGMAKER_NAME = 'MV'/'MZ'.
func detectKind(src []byte) string {
	s := string(src)
	if strings.Contains(s, "RPG-MV-Ace") ||
		(strings.Contains(s, "RPGMAKER_ENGINE") && strings.Contains(s, "Pixi")) {
		return "RPG-MV-Ace"
	}
	if strings.Contains(s, "RPGMAKER_NAME") && (strings.Contains(s, "'MV'") || strings.Contains(s, `"MV"`)) {
		return "MV original"
	}
	if strings.Contains(s, "RPGMAKER_NAME") && (strings.Contains(s, "'MZ'") || strings.Contains(s, `"MZ"`)) {
		return "MZ original"
	}
	return "desconocido"
}

func missingPluginFiles(root string, plugins []string) []string {
	var out []string
	for _, name := range plugins {
		p := filepath.Join(root, "js", "plugins", name+".js")
		if st, err := os.Stat(p); err != nil || st.IsDir() {
			out = append(out, name)
		}
	}
	sort.Strings(out)
	return out
}

// extStats walks dir (if present) and aggregates file sizes by extension.
func extStats(dir string) ExtStats {
	st := ExtStats{ByExt: map[string]*ExtStat{}}
	_ = filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || !d.Type().IsRegular() {
			return nil
		}
		e := strings.ToLower(filepath.Ext(d.Name()))
		if e == "" {
			e = "(sin ext)"
		}
		x := st.ByExt[e]
		if x == nil {
			x = &ExtStat{}
			st.ByExt[e] = x
		}
		x.Count++
		if i, err := d.Info(); err == nil {
			x.Bytes += i.Size()
			st.TotalBytes += i.Size()
		}
		st.Total++
		return nil
	})
	return st
}

// assetIndex indexes base names per folder (img/* and audio/*) so reference
// checks are exact (case-sensitive): MV data names are generated by the
// editor with the real file casing.
func assetIndex(root string) map[string]map[string]bool {
	idx := map[string]map[string]bool{} // dir rel ("img/characters") -> base set
	for _, top := range []string{"img", "audio"} {
		_ = filepath.WalkDir(filepath.Join(root, top), func(path string, d fs.DirEntry, err error) error {
			if err != nil || !d.Type().IsRegular() {
				return nil
			}
			rel, rerr := filepath.Rel(root, path)
			if rerr != nil {
				return nil
			}
			dir := filepath.ToSlash(filepath.Dir(rel))
			base := strings.TrimSuffix(d.Name(), filepath.Ext(d.Name()))
			set := idx[dir]
			if set == nil {
				set = map[string]bool{}
				idx[dir] = set
			}
			set[base] = true
			return nil
		})
	}
	return idx
}

// hasAny reports whether any of dirs holds base (with any extension).
func hasAny(idx map[string]map[string]bool, dirs []string, base string) bool {
	for _, d := range dirs {
		if set := idx[d]; set != nil && set[base] {
			return true
		}
	}
	return false
}

// img/audio folder candidates per data key (several folders are tried so a
// game with a custom layout never triggers a false positive).
var (
	characterDirs = []string{"img/characters", "img/chara"}
	faceDirs      = []string{"img/faces"}
	battlerDirs   = []string{"img/sv_actors", "img/sv_enemies"}
	parallaxDirs  = []string{"img/parallaxes"}
	titleDirs     = []string{"img/titles"}
	pictureDirs   = []string{"img/pictures"}
	audioDirs     = []string{"audio/bgm", "audio/bgs", "audio/me", "audio/se"}
)

// windowsPathFiles lists the JS files that build asset/save paths with
// Windows separators (backslash literals around img/audio). v0.14.4: the
// always-on winpaths patch normalizes them at runtime for the target
// platform; the list documents which plugins depend on it.
func windowsPathFiles(root string) []string {
	patterns := []string{`\img\`, `img\\`, `\\img`, `\audio\`, `audio\\`, `\\audio`}
	var out []string
	_ = filepath.WalkDir(filepath.Join(root, "js"), func(p string, d fs.DirEntry, err error) error {
		if err != nil || !d.Type().IsRegular() || !strings.EqualFold(filepath.Ext(p), ".js") {
			return nil
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return nil
		}
		s := string(b)
		for _, pat := range patterns {
			if strings.Contains(s, pat) {
				rel, rerr := filepath.Rel(root, p)
				if rerr != nil {
					rel = p
				}
				out = append(out, filepath.ToSlash(rel))
				break
			}
		}
		return nil
	})
	sort.Strings(out)
	return out
}

// brokenRefs finds names referenced by the data JSON that have no file on
// disk: known System.json-style keys, event codes 101 (face), 231 (picture)
// and 132/133/241/245/249/250 (audio), plus plugin audio "name" objects.
func brokenRefs(root string) []string {
	idx := assetIndex(root)
	seen := map[string]bool{}
	var out []string
	add := func(dirs []string, base string, where string) {
		base = strings.TrimSpace(base)
		if base == "" || strings.Contains(base, "/") || strings.Contains(base, "\\") {
			return
		}
		if hasAny(idx, dirs, base) {
			return
		}
		key := where + "|" + base
		if seen[key] {
			return
		}
		seen[key] = true
		out = append(out, fmt.Sprintf("%s: %q no existe", where, base))
	}

	var walkValue func(dir string, key string, v any)
	walkValue = func(dir string, key string, v any) {
		switch val := v.(type) {
		case map[string]any:
			// objeto de audio estilo MV: {"name": "...", "volume": N, "pitch": N}
			// (cubre bgm/bgs/me/se de System.json, Troops.json y eventos)
			if n, ok := val["name"].(string); ok && n != "" {
				if _, hasVol := val["volume"]; hasVol {
					add(audioDirs, n, "audio")
				}
			}
			for k, child := range val {
				walkValue(dir, k, child)
			}
		case []any:
			for _, child := range val {
				walkValue(dir, key, child)
			}
		case string:
			switch key {
			case "characterName":
				add(characterDirs, val, "img/characters")
			case "faceName":
				add(faceDirs, val, "img/faces")
			case "battlerName":
				add(battlerDirs, val, "img/sv_actors|sv_enemies")
			case "parallaxName":
				add(parallaxDirs, val, "img/parallaxes")
			case "title1Name", "title2Name":
				add(titleDirs, val, "img/titles")
			}
		}
	}

	// generic walk of every data/*.json (System, Actors, Items, Troops…)
	for _, f := range engine.Files(filepath.Join(root, "data")) {
		if !strings.EqualFold(filepath.Ext(f), ".json") {
			continue
		}
		b, err := os.ReadFile(f)
		if err != nil {
			continue
		}
		var v any
		if json.Unmarshal(b, &v) != nil {
			continue
		}
		walkValue(filepath.Dir(f), "", v)
	}

	// event commands in Map*.json (targeted codes)
	for _, f := range engine.Files(filepath.Join(root, "data")) {
		base := filepath.Base(f)
		if !strings.HasPrefix(base, "Map") || !strings.HasSuffix(base, ".json") {
			continue
		}
		checkMapEvents(f, idx, add)
	}
	sort.Strings(out)
	return out
}

type mapEvents struct {
	Events []struct {
		Pages []struct {
			List []struct {
				Code   int               `json:"code"`
				Params []json.RawMessage `json:"parameters"`
			} `json:"list"`
		} `json:"pages"`
	} `json:"events"`
}

func checkMapEvents(file string, idx map[string]map[string]bool, add func(dirs []string, base, where string)) {
	b, err := os.ReadFile(file)
	if err != nil {
		return
	}
	var m mapEvents
	if json.Unmarshal(b, &m) != nil {
		return
	}
	for _, ev := range m.Events {
		for _, pg := range ev.Pages {
			for _, cmd := range pg.List {
				switch cmd.Code {
				case 101: // mostrar texto: params[0] = cara
					if len(cmd.Params) > 0 {
						var s string
						if json.Unmarshal(cmd.Params[0], &s) == nil {
							add(faceDirs, s, "img/faces (código 101)")
						}
					}
				case 231: // mostrar imagen: params[1] = nombre
					if len(cmd.Params) > 1 {
						var s string
						if json.Unmarshal(cmd.Params[1], &s) == nil {
							add(pictureDirs, s, "img/pictures (código 231)")
						}
					}
				case 132, 241: // cambiar/reproducir BGM
					audioParam(cmd, 0, "audio/bgm", idx, add)
				case 133, 249: // cambiar/reproducir ME
					audioParam(cmd, 0, "audio/me", idx, add)
				case 245: // cambiar BGS
					audioParam(cmd, 0, "audio/bgs", idx, add)
				case 250: // reproducir SE
					audioParam(cmd, 0, "audio/se", idx, add)
				}
			}
		}
	}
}

func audioParam(cmd struct {
	Code   int               `json:"code"`
	Params []json.RawMessage `json:"parameters"`
}, i int, dir string, idx map[string]map[string]bool, add func(dirs []string, base, where string)) {
	if len(cmd.Params) <= i {
		return
	}
	var obj struct {
		Name string `json:"name"`
	}
	if json.Unmarshal(cmd.Params[i], &obj) != nil || obj.Name == "" {
		return
	}
	add([]string{dir}, obj.Name, dir+" (código "+fmt.Sprint(cmd.Code)+")")
}

// buildWarnings turns the findings into the warnings list (the "problems"
// verdict comes from the dedicated fields).
func buildWarnings(r *Report) []string {
	var w []string
	if r.Engine.Kind == "desconocido" && len(r.Engine.Present) > 0 {
		w = append(w, "no se pudo identificar la distribución del CoreScript")
	}
	if r.Engine.MixerPlugin {
		w = append(w, "proyecto con el plugin RPG Mixer de RPG-MV-Ace (audio multiformato en runtime)")
	}
	if r.Images.ByExt[".png"] != nil || r.Images.ByExt[".jpg"] != nil {
		var n int
		var b int64
		for _, e := range []string{".png", ".jpg", ".jpeg"} {
			if x := r.Images.ByExt[e]; x != nil {
				n += x.Count
				b += x.Bytes
			}
		}
		w = append(w, fmt.Sprintf("%d imágenes PNG/JPG (%.1f MB) son candidatas a AVIF en el build", n, float64(b)/1048576))
	}
	if x := r.Audio.ByExt[".wav"]; x != nil && x.Count > 0 {
		w = append(w, fmt.Sprintf("%d archivos de audio WAV (%.1f MB) pueden convertirse a OGG Opus (paso audio del build)", x.Count, float64(x.Bytes)/1048576))
	}
	if r.Audit != nil && len(r.Audit.Candidates) > 0 {
		w = append(w, fmt.Sprintf("auditoría: %d recursos sin referencias (%.1f MB) se podarían en el build", len(r.Audit.Candidates), float64(r.Audit.FreedBytes)/1048576))
	}
	if r.Webview != nil && !r.Webview.Found {
		w = append(w, "webview del sistema no encontrado (los releases desktop usan el runtime taurin vendored)")
	}
	if strings.HasPrefix(r.Runtime, "no vendorizado") {
		w = append(w, "runtime taurin no vendorizado para la plataforma (el build empaquetará el juego sin runtime)")
	}
	return w
}
