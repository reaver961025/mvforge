package config_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/reaver961025/mvforge/pkg/config"
)

func TestPresetEfforts(t *testing.T) {
	cases := map[string]int{
		"balanced": 5,
		"":         5,
		"fast":     8,
		"max":      2,
		"Balanced": 5, // case-insensitive
	}
	for preset, want := range cases {
		if got := config.PresetEffort(preset); got != want {
			t.Errorf("PresetEffort(%q) = %d, want %d", preset, got, want)
		}
	}
}

func TestDefaultIsBalanced(t *testing.T) {
	cfg := config.Default()
	if cfg.Conversions.Preset != config.PresetBalanced {
		t.Errorf("default preset = %q, want balanced", cfg.Conversions.Preset)
	}
	if cfg.Avif.Effort != config.PresetEffort(config.PresetBalanced) {
		t.Errorf("default effort = %d, want %d", cfg.Avif.Effort, config.PresetEffort(config.PresetBalanced))
	}
	if !cfg.Conversions.Cache {
		t.Error("el caché de conversiones debe estar activado por defecto")
	}
}

func TestEffectiveEffort(t *testing.T) {
	// effort explícito gana sobre el preset
	c := config.Conversions{Preset: "fast", Effort: 3}
	if c.EffectiveEffort() != 3 {
		t.Errorf("EffectiveEffort = %d, want 3 (explícito)", c.EffectiveEffort())
	}
	// sin effort explícito, el preset decide
	c = config.Conversions{Preset: "max", Effort: -1}
	if c.EffectiveEffort() != 2 {
		t.Errorf("EffectiveEffort = %d, want 2 (preset max)", c.EffectiveEffort())
	}
	c = config.Conversions{Preset: "fast", Effort: -1}
	if c.EffectiveEffort() != 8 {
		t.Errorf("EffectiveEffort = %d, want 8 (preset fast)", c.EffectiveEffort())
	}
}

func TestLoadPresetOverrides(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "mvforge.toml")

	// [conversions] preset manda cuando [avif] effort no está fijado
	os.WriteFile(path, []byte("[conversions]\npreset = \"fast\"\n"), 0o644)
	cfg, err := config.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Avif.Effort != 8 {
		t.Errorf("effort tras preset fast = %d, want 8", cfg.Avif.Effort)
	}

	// effort explícito en [conversions] gana sobre el preset
	os.WriteFile(path, []byte("[conversions]\npreset = \"fast\"\neffort = 2\n"), 0o644)
	cfg, _ = config.Load(path)
	if cfg.Avif.Effort != 2 {
		t.Errorf("effort explícito = %d, want 2", cfg.Avif.Effort)
	}

	// effort explícito en [avif] (legacy) se respeta
	os.WriteFile(path, []byte("[avif]\neffort = 1\n"), 0o644)
	cfg, _ = config.Load(path)
	if cfg.Avif.Effort != 1 {
		t.Errorf("effort legacy = %d, want 1", cfg.Avif.Effort)
	}

	// preset desconocido → error de validación
	os.WriteFile(path, []byte("[conversions]\npreset = \"turbo\"\n"), 0o644)
	if _, err := config.Load(path); err == nil {
		t.Error("preset inválido debía fallar la validación")
	}

	// effort fuera de rango → error
	os.WriteFile(path, []byte("[conversions]\neffort = 11\n"), 0o644)
	if _, err := config.Load(path); err == nil {
		t.Error("effort=11 debía fallar la validación")
	}
}

func TestCacheOff(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "mvforge.toml")
	os.WriteFile(path, []byte("[conversions]\ncache = false\n"), 0o644)
	cfg, err := config.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Conversions.CacheEnabled("linux") {
		t.Error("cache=false debía deshabilitar el caché")
	}
}
