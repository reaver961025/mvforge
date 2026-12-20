// Package corecheck inspects the RPG Maker MV engine core of a project: it
// reads the versions the core itself declares (Utils.RPGMAKER_VERSION in
// js/rpg_core.js and the pixi version embedded in js/libs/pixi.js) and can
// transplant an updated core (RPG-MV-Ace, pixi 5/8 rebuilds,…) into a
// staging copy, rewriting index.html's engine script list.
//
// Detection is generic on purpose: it parses whatever the files declare
// instead of hardcoding a fork's specifics, so a pixi 5.3.3 rebuild
// (kins-dev), a Pixi v8 migration (RPG-MV-Ace) or a stock 4.5.x core are
// all reported in the same shape.
package corecheck

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// Info is the engine core state of a project.
type Info struct {
	// RpgMakerVersion is Utils.RPGMAKER_VERSION from rpg_core.js (e.g.
	// "1.6.2"); empty when the file does not declare it.
	RpgMakerVersion string `json:"rpgmaker_version"`
	// PixiVersion is the version embedded in js/libs/pixi.js (e.g. "4.5.6");
	// empty when the file is missing or declares nothing parseable.
	PixiVersion string `json:"pixi_version"`
	// PixiMajor is the leading component of PixiVersion (0 when unknown).
	PixiMajor int `json:"pixi_major"`
	// CoreFiles lists the js/rpg_*.js files present in the project.
	CoreFiles []string `json:"core_files"`
	// Updated is true when the pixi core is not the stock v4 line
	// (major >= 5: pixi 5 rebuilds, RPG-MV-Ace v8 migration, …).
	Updated bool `json:"updated"`
}

var (
	rpgmakerVerRe = regexp.MustCompile(`RPGMAKER_VERSION\s*=\s*['"]([^'"]+)['"]`)
	pixiVerRes    = []*regexp.Regexp{
		regexp.MustCompile(`PIXI\.VERSION\s*=\s*['"]([^'"]+)['"]`),
		regexp.MustCompile(`version\s*[:=]\s*['"](\d+\.\d+\.\d+)['"]`),
		regexp.MustCompile(`PixiJS\s+v?(\d+\.\d+\.\d+)`),
	}
)

// Detect inspects the core of the project rooted at root. Missing files or
// undeclared versions are not errors — the Info simply carries zeros, so it
// is safe on minimal projects.
func Detect(root string) *Info {
	info := &Info{}
	// v0.15: el core puede ser MV (js/rpg_core.js) o MZ (js/rmmz_core.js);
	// ambos declaran Utils.RPGMAKER_VERSION y ship-ean pixi en js/libs/.
	coreFile := ""
	for _, cand := range []string{"js/rpg_core.js", "js/rmmz_core.js"} {
		if b, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(cand))); err == nil {
			coreFile = cand
			if m := rpgmakerVerRe.FindSubmatch(b); m != nil {
				info.RpgMakerVersion = string(m[1])
			}
			break
		}
	}
	_ = coreFile
	if b, err := os.ReadFile(filepath.Join(root, "js", "libs", "pixi.js")); err == nil {
		for _, re := range pixiVerRes {
			if m := re.FindSubmatch(b); m != nil {
				info.PixiVersion = string(m[1])
				break
			}
		}
	}
	if v := strings.SplitN(info.PixiVersion, ".", 2)[0]; v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			info.PixiMajor = n
		}
	}
	matches, _ := filepath.Glob(filepath.Join(root, "js", "rpg_*.js"))
	mzMatches, _ := filepath.Glob(filepath.Join(root, "js", "rmmz_*.js"))
	matches = append(matches, mzMatches...)
	for _, p := range matches {
		info.CoreFiles = append(info.CoreFiles, "js/"+filepath.Base(p))
	}
	sort.Strings(info.CoreFiles)
	info.Updated = info.PixiMajor >= 5
	return info
}

// Summary renders the one-line identity of the core.
func (i *Info) Summary() string {
	core := i.RpgMakerVersion
	if core == "" {
		core = "versión no declarada"
	}
	pixi := i.PixiVersion
	if pixi == "" {
		pixi = "desconocida"
	}
	tag := ""
	if i.Updated {
		tag = " · core actualizado (pixi >= 5)"
	}
	return fmt.Sprintf("MV/MZ %s · pixi %s%s", core, pixi, tag)
}

// HasCoreFiles reports whether the directory looks like it contains an MV
// engine core (used to validate an upgrade source).
func (i *Info) HasCoreFiles() bool {
	return len(i.CoreFiles) > 0 || i.PixiVersion != ""
}
