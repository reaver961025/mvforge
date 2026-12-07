// Package patches is the registry of optional engine patches (roadmap
// proposal E). Instead of hard-coding injections, each patch is a versioned,
// idempotent, opt-in step applied to the staged copy during build. The goal
// is compatibility with legacy plugins: nothing is injected unless the user
// selects it, and the safer patches avoid overriding engine functions
// entirely.
//
// The registry currently ships: errlog (runtime error logger, default-on via
// its legacy [error_log] switch), resolution (dynamic resolution scaling via
// pure CSS) and preload (aggressive background preloading driven by a
// build-time manifest).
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
	// Apply injects the patch into the project rooted at root. It must be
	// idempotent. Returns true when something was written.
	Apply func(root string) (bool, error)
}

// Registry lists every known patch, in application order.
var Registry = []*Patch{
	errlogPatch(),
	resolutionPatch(),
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

// Select builds the ordered list of patches to apply: errlog follows its
// legacy switch; everything else is opt-in through the enabled list.
// Unknown IDs are skipped (the caller reports them).
func Select(legacyErrLog bool, enabled []string) []*Patch {
	on := map[string]bool{}
	for _, p := range Registry {
		if p.DefaultOn && legacyErrLog {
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
