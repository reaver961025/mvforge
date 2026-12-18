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
        Avif        Avif        `toml:"avif"`
        Audio       Audio       `toml:"audio"`
        Conversions Conversions `toml:"conversions"`
        Prune       Prune       `toml:"prune"`
        ErrorLog    ErrorLog    `toml:"error_log"`
        Patches     Patches     `toml:"patches"`
        Core        Core        `toml:"core"`
        Package     Package     `toml:"package"`
        Runtime     Runtime     `toml:"runtime"`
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

// Audio controls the audio stage: dead-format purge + final format
// transcoding (v0.14).
type Audio struct {
        // Enabled runs the audio step on the staged copy: purges audio files in
        // formats the engine will never request on the target, converts
        // WAV→OGG Opus (legacy) and transcodes to the final Format when set.
        // It requires an encoder (third_party/audioconv or system ffmpeg/opusenc);
        // when none is found the transcode is skipped with a warning (the format
        // purge still applies).
        Enabled bool `toml:"enabled"`
        // Format is the final audio format of the release: "" / "keep" (default —
        // only WAV→OGG Opus, as in v0.13) or "opus" (OGG Opus), "vorbis"/"ogg",
        // "mp3" or "aac"/"m4a" — every audio file is re-encoded to it. opus and
        // vorbis travel inside ".ogg" so the unpatched engine loads them; mp3/aac
        // patch AudioManager.audioFileExt (pkg/refrewrite) to request their
        // extension.
        Format string `toml:"format"`
        // Bitrate is the target kbit/s (Opus is VBR around it). 0 = the format's
        // default: opus 64, vorbis 80, mp3 96, aac 96. Legacy WAV→OGG keeps 96.
        Bitrate int `toml:"bitrate"`
        // KeepExts are the audio extensions the release keeps (format purge):
        // referenced audio in any other extension is pruned (the engine requests
        // these extensions at runtime). Empty = automatic: ".ogg" on desktop
        // platforms, plus ".m4a" when the build includes the web format (Safari).
        KeepExts []string `toml:"keep_exts"`
}

// Avif controls PNG/JPG -> AVIF conversion.
type Avif struct {
        Enabled        bool `toml:"enabled"`
        DefaultQuality int  `toml:"default_quality"`
        // Folders maps img/<subfolder> -> quality (e.g. pictures = 75).
        Folders map[string]int `toml:"folders"`
        // Effort is the encoder speed: 0 slowest/best compression, 10 fastest.
        // The fine-grained CLI/config control lives in [conversions] (Presets +
        // Effort override); this field keeps the effective value.
        Effort int `toml:"effort"`
}

// Conversions controls the conversion cache and the AVIF compression
// presets: fine-grained control over how hard the encoder works.
type Conversions struct {
        // Preset is a named compression profile: "balanced" (default — good
        // ratio at usable speed), "fast" (quick builds) or "max" (smallest
        // files, slowest). It sets Effort when the user did not pin one.
        Preset string `toml:"preset"`
        // Effort overrides the preset's effort: 0 slowest/best compression,
        // 10 fastest. -1 (default) = follow the preset.
        Effort int `toml:"effort"`
        // Cache persists AVIF/audio conversions between builds so variants
        // (language, distribution formats) reuse them instead of
        // re-encoding (default true).
        Cache bool `toml:"cache"`
        // CacheDir overrides WHERE the conversion cache lives. Empty (default)
        // = next to the game tree but NEVER inside it:
        // <parent-of-game-root>/.mvforge-cache. Relative paths resolve
        // against the detected game root. The env var MVFORGE_CACHE_DIR also
        // sets it (config wins). The cache must never live inside the game
        // tree: it once got packaged into www/ of a release.
        CacheDir string `toml:"cache_dir"`
        // CleanCache prunes stale cache entries (missing metadata) at the
        // start of a build.
        CleanCache bool `toml:"clean_cache"`
}

// Preset efforts for [conversions] preset. The mapping is deliberately
// conservative: AVIF encoding time grows super-linearly below ~4.
const (
        PresetBalanced = "balanced"
        PresetFast     = "fast"
        PresetMax      = "max"
)

// PresetEffort returns the avifenc effort for a preset name.
func PresetEffort(preset string) int {
        switch strings.ToLower(strings.TrimSpace(preset)) {
        case PresetFast:
                return 8
        case PresetMax:
                return 2
        default: // balanced y "" — el default balanceado pedido
                return 5
        }
}

// EffectiveEffort resolves the effort actually used: an explicit
// [conversions] effort (>= 0) wins; else the preset decides.
func (c Conversions) EffectiveEffort() int {
        if c.Effort >= 0 && c.Effort <= 10 {
                return c.Effort
        }
        return PresetEffort(c.Preset)
}

// CacheEnabled reports whether the conversion cache is on for the build.
func (c Conversions) CacheEnabled(platform string) bool {
        return c.Cache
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
                        Effort: PresetEffort(PresetBalanced),
                },
                Audio: Audio{
                        Enabled: true,
                },
                Conversions: Conversions{
                        Preset:     PresetBalanced,
                        Effort:     -1, // sigue al preset
                        Cache:      true,
                        CleanCache: false,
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
        switch c.Conversions.Preset {
        case "", PresetBalanced, PresetFast, PresetMax:
        default:
                return fmt.Errorf("config: conversions.preset must be %s|%s|%s, got %q",
                        PresetBalanced, PresetFast, PresetMax, c.Conversions.Preset)
        }
        if c.Conversions.Effort < -1 || c.Conversions.Effort > 10 {
                return fmt.Errorf("config: conversions.effort must be -1 (preset) or 0..10, got %d", c.Conversions.Effort)
        }
        if err := c.validateAudio(); err != nil {
                return err
        }
        switch c.Package.Compression {
        case "store", "fast", "normal", "max":
        default:
                return fmt.Errorf("config: package.compression must be store|fast|normal|max, got %q", c.Package.Compression)
        }
        return nil
}

// validateAudio normaliza y valida [audio]: format (con aliases ogg→vorbis y
// m4a→aac), bitrate y keep_exts. La normalización muta la config para que el
// pipeline compare siempre contra valores canónicos.
func (c *Config) validateAudio() error {
        c.Audio.Format = strings.ToLower(strings.TrimSpace(c.Audio.Format))
        switch c.Audio.Format {
        case "", "keep":
                c.Audio.Format = ""
        case "opus", "vorbis", "mp3", "aac":
        case "ogg":
                c.Audio.Format = "vorbis"
        case "m4a":
                c.Audio.Format = "aac"
        default:
                return fmt.Errorf("config: audio.format debe ser keep|opus|vorbis|mp3|aac, got %q", c.Audio.Format)
        }
        if c.Audio.Bitrate != 0 && (c.Audio.Bitrate < 8 || c.Audio.Bitrate > 512) {
                return fmt.Errorf("config: audio.bitrate debe ser 0 (default del formato) o 8..512 kbit/s, got %d", c.Audio.Bitrate)
        }
        for i, e := range c.Audio.KeepExts {
                e = strings.ToLower(strings.TrimSpace(e))
                if !strings.HasPrefix(e, ".") {
                        e = "." + e
                }
                switch e {
                case ".ogg", ".m4a", ".mp3", ".wav", ".aac", ".flac", ".opus", ".aiff", ".aif", ".wma":
                default:
                        return fmt.Errorf("config: audio.keep_exts contiene una extensión de audio desconocida %q", e)
                }
                c.Audio.KeepExts[i] = e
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
// After merging, [conversions] preset/effort resolves to the effective
// Avif.Effort (the old [avif] effort field keeps working: an explicit
// effort in [avif] that differs from the preset default wins only when
// [conversions] effort is unset — coherent with the old behavior).
func Load(path string) (Config, error) {
        cfg := Default()
        if path == "" {
                cfg.applyPresetEffort()
                return cfg, cfg.Validate()
        }
        if _, err := os.Stat(path); os.IsNotExist(err) {
                cfg.applyPresetEffort()
                return cfg, cfg.Validate()
        }
        if _, err := toml.DecodeFile(path, &cfg); err != nil {
                return Default(), fmt.Errorf("config: %w", err)
        }
        cfg.applyPresetEffort()
        return cfg, cfg.Validate()
}

// applyPresetEffort resolves [conversions] into Avif.Effort: an explicit
// [avif] effort written by the user (≠ the built-in default) pins the
// effort; otherwise the [conversions] preset/effort decides.
func (c *Config) applyPresetEffort() {
        if c.Conversions.Effort >= 0 {
                c.Avif.Effort = c.Conversions.Effort
                return
        }
        const builtinDefault = 5 // PresetEffort(balanced): Default() lo usa
        if c.Avif.Effort != builtinDefault {
                return // effort explícito del usuario: se respeta
        }
        c.Avif.Effort = PresetEffort(c.Conversions.Preset)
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
