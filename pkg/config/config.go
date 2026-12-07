// Package config holds mvforge's configuration (TOML) including the
// per-subfolder AVIF quality map.
package config

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/BurntSushi/toml"
)

// Config is the root configuration.
type Config struct {
	Avif     Avif     `toml:"avif"`
	Audio    Audio    `toml:"audio"`
	Prune    Prune    `toml:"prune"`
	ErrorLog ErrorLog `toml:"error_log"`
	Patches  Patches  `toml:"patches"`
	Core     Core     `toml:"core"`
	Package  Package  `toml:"package"`
	Runtime  Runtime  `toml:"runtime"`
}

// Core upgrades the engine core of the staged copy.
type Core struct {
	// UpgradeDir points at the updated core to transplant (RPG-MV-Ace,
	// pixi 5/8 rebuilds, …): a full MV project or a bare folder with js/.
	// Empty disables the step. See pkg/corecheck.
	UpgradeDir string `toml:"upgrade_dir"`
}

// Patches selects optional engine patches (see pkg/patches).
type Patches struct {
	// Enabled lists opt-in patch IDs applied to the staged copy, e.g.
	// ["resolution", "preload"]. The errlog patch follows [error_log]
	// instead; unknown IDs warn and are skipped.
	Enabled []string `toml:"enabled"`
}

// Audio controls WAV -> OGG Opus conversion.
type Audio struct {
	// Enabled converts audio/*.wav to .ogg (Opus 96k) on the staged copy.
	// It requires an encoder (third_party/audioconv or system ffmpeg/opusenc);
	// when none is found the step is skipped with a warning.
	Enabled bool `toml:"enabled"`
}

// Avif controls PNG/JPG -> AVIF conversion.
type Avif struct {
	Enabled        bool `toml:"enabled"`
	DefaultQuality int  `toml:"default_quality"`
	// Folders maps img/<subfolder> -> quality (e.g. pictures = 75).
	Folders map[string]int `toml:"folders"`
	// Effort is the encoder speed: 0 slowest/best compression, 10 fastest.
	Effort int `toml:"effort"`
}

// Prune controls unused-asset removal.
type Prune struct {
	Enabled bool `toml:"enabled"`
	// Keep is a list of glob paths (relative to the game root) always kept.
	Keep []string `toml:"keep"`
	// KeepSystemImg keeps all of img/system (engine hardcodes several of
	// those files; default true).
	KeepSystemImg bool `toml:"keep_system_img"`
}

// ErrorLog controls runtime error logging injection.
type ErrorLog struct {
	Enabled bool `toml:"enabled"`
}

// Package controls release packaging.
type Package struct {
	// Compression is one of: store, fast, normal, max (default max).
	Compression string `toml:"compression"`
	// Formats selects installer outputs: portable, sfx, deb, appimage.
	Formats []string `toml:"formats"`
}

// Runtime controls the taurin runtime selection.
type Runtime struct {
	// Platforms to emit: windows, linux (defaults both).
	Platforms []string `toml:"platforms"`
	// Engine picks the taurin runtime flavor: "wry" (default — the system
	// WebView: WebView2, WKWebView, WebKitGTK) or "cef" (Tauri 3.0
	// tauri-runtime-cef — the release bundles its own Chromium build).
	Engine string `toml:"engine"`
	// CefDir is the CEF distribution installed next to the cef runtime
	// (icudtl.dat, libcef.so/libcef.dll, chrome_elf.dll, *.pak, locales/…).
	// Relative paths resolve against the project root.
	CefDir string `toml:"cef_dir"`
}

// Default returns the built-in configuration.
func Default() Config {
	return Config{
		Avif: Avif{
			Enabled:        true,
			DefaultQuality: 100,
			Folders: map[string]int{
				"pictures": 75,
			},
			Effort: 4,
		},
		Audio: Audio{
			Enabled: true,
		},
		Prune: Prune{
			Enabled:       true,
			Keep:          []string{},
			KeepSystemImg: true,
		},
		ErrorLog: ErrorLog{Enabled: true},
		Patches:  Patches{Enabled: []string{}},
		Package: Package{
			Compression: "max",
			Formats:     []string{"portable"},
		},
		Runtime: Runtime{
			Platforms: []string{"linux", "windows"},
			Engine:    "wry",
		},
	}
}

// Validate normalizes and checks the configuration.
func (c *Config) Validate() error {
	if c.Avif.DefaultQuality < 0 || c.Avif.DefaultQuality > 100 {
		return fmt.Errorf("config: avif.default_quality must be 0..100, got %d", c.Avif.DefaultQuality)
	}
	for folder, q := range c.Avif.Folders {
		if q < 0 || q > 100 {
			return fmt.Errorf("config: avif.folders.%s quality must be 0..100, got %d", folder, q)
		}
		folder = strings.TrimSpace(folder)
		if folder != filepath.Clean(folder) || strings.HasPrefix(folder, ".") || strings.Contains(folder, "..") {
			return fmt.Errorf("config: avif.folders key %q is not a simple folder name", folder)
		}
	}
	if c.Avif.Effort < 0 || c.Avif.Effort > 10 {
		return fmt.Errorf("config: avif.effort must be 0..10, got %d", c.Avif.Effort)
	}
	switch c.Package.Compression {
	case "store", "fast", "normal", "max":
	default:
		return fmt.Errorf("config: package.compression must be store|fast|normal|max, got %q", c.Package.Compression)
	}
	return nil
}

// QualityFor returns the AVIF quality for the given img/ subfolder.
func (a Avif) QualityFor(subfolder string) int {
	if q, ok := a.Folders[strings.ToLower(strings.TrimSpace(subfolder))]; ok {
		return clamp(q)
	}
	// Also match nested paths like "ui/Portraits" against the first segment.
	if i := strings.Index(subfolder, "/"); i > 0 {
		if q, ok := a.Folders[strings.ToLower(subfolder[:i])]; ok {
			return clamp(q)
		}
	}
	return clamp(a.DefaultQuality)
}

// QualityForPath returns the quality for a file path relative to img/.
func (a Avif) QualityForPath(relPath string) int {
	relPath = filepath.ToSlash(relPath)
	if i := strings.Index(relPath, "/"); i > 0 {
		return a.QualityFor(relPath[:i])
	}
	return clamp(a.DefaultQuality)
}

func clamp(q int) int {
	if q < 0 {
		return 0
	}
	if q > 100 {
		return 100
	}
	return q
}

// Load reads a TOML file over the defaults (missing fields keep defaults).
func Load(path string) (Config, error) {
	cfg := Default()
	if path == "" {
		return cfg, cfg.Validate()
	}
	if _, err := os.Stat(path); os.IsNotExist(err) {
		return cfg, cfg.Validate()
	}
	if _, err := toml.DecodeFile(path, &cfg); err != nil {
		return Default(), fmt.Errorf("config: %w", err)
	}
	return cfg, cfg.Validate()
}

// Save writes the configuration to a TOML file.
func Save(path string, c Config) error {
	var sb strings.Builder
	enc := toml.NewEncoder(&sb)
	if err := enc.Encode(c); err != nil {
		return err
	}
	return os.WriteFile(path, []byte(sb.String()), 0o644)
}

// CompressionLevel maps the friendly name to a 7z -mx level.
func (p Package) CompressionLevel() int {
	switch p.Compression {
	case "store":
		return 0
	case "fast":
		return 3
	case "normal":
		return 5
	case "max":
		return 9
	default:
		return 9
	}
}
