// Package patches is the registry of optional engine patches (roadmap
// proposal E). Instead of hard-coding injections, each patch is a versioned,
// idempotent, opt-in step applied to the staged copy during build. The goal
// is compatibility with legacy plugins: nothing is injected unless the user
// selects it, and the safer patches avoid overriding engine functions
// entirely.
//
// The registry currently ships: errlog (runtime error logger, default-on via
// its legacy [error_log] switch), resolution (NW.js stretch-mode parity,
// always-on), winpaths (Windows-separator normalization for the fs/path
// modules, always-on), nwshim (NW.js/Node shim for cef, always-on) and
// preload (aggressive background preloading driven by a build-time
// manifest).
package patches

// Patch is one optional engine patch in the registry.
type Patch struct {
	// ID is the config identifier (e.g. "resolution").
	ID string
	// Name is a short human label.
	Name string
	// Description explains what the patch does (shown by `patches list`).
	Description string
	// Version of the patch itself, bumped when its content changes.
	Version string
	// DefaultOn marks patches whose activation follows their own legacy
	// config (only errlog today); the rest are opt-in via [patches].
	DefaultOn bool
	// AlwaysOn marks patches applied to every build regardless of config
	// (resolution, winpaths and nwshim today): they fix behavior broken by
	// design in mvforge's runtimes, not optional extras. There is no way to
	// disable them from [patches]; the injected file makes the change
	// explicit and easily inspectable.
	AlwaysOn bool
	// Apply injects the patch into the project rooted at root. It must be
	// idempotent. Returns true when something was written.
	Apply func(root string) (bool, error)
}

// Registry lists every known patch, in application order. winpaths runs
// BEFORE nwshim: injectHeadScript inserts right after <head>, so the LAST
// applied patch ends up FIRST in the HTML — this order puts the winpaths
// script after the nwshim script in the file, where the shim's require
// already exists on cef.
var Registry = []*Patch{
	errlogPatch(),
	resolutionPatch(),
	winpathsPatch(),
	nwshimPatch(),
	preloadPatch(),
}

// Get returns the patch with the given ID, or nil.
func Get(id string) *Patch {
	for _, p := range Registry {
		if p.ID == id {
			return p
		}
	}
	return nil
}

// IDs returns the known patch IDs in registry order.
func IDs() []string {
	out := make([]string, 0, len(Registry))
	for _, p := range Registry {
		out = append(out, p.ID)
	}
	return out
}

// Select builds the ordered list of patches to apply: always-on patches run
// on every build, errlog follows its legacy switch and everything else is
// opt-in through the enabled list. Unknown IDs are skipped (the caller
// reports them).
func Select(legacyErrLog bool, enabled []string) []*Patch {
	on := map[string]bool{}
	for _, p := range Registry {
		if p.AlwaysOn || (p.DefaultOn && legacyErrLog) {
			on[p.ID] = true
		}
	}
	for _, id := range enabled {
		if Get(id) != nil {
			on[id] = true
		}
	}
	var out []*Patch
	for _, p := range Registry {
		if on[p.ID] {
			out = append(out, p)
		}
	}
	return out
}
