package config_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/reaver961025/mvforge/pkg/config"
)

func TestDefaults(t *testing.T) {
	c := config.Default()
	if err := c.Validate(); err != nil {
		t.Fatalf("default config invalid: %v", err)
	}
	if c.Avif.DefaultQuality != 100 {
		t.Errorf("DefaultQuality = %d", c.Avif.DefaultQuality)
	}
	if c.Avif.QualityFor("pictures") != 75 {
		t.Errorf("pictures quality = %d, want 75", c.Avif.QualityFor("pictures"))
	}
	if c.Avif.QualityFor("tilesets") != 100 {
		t.Errorf("tilesets quality = %d, want 100", c.Avif.QualityFor("tilesets"))
	}
	if c.Package.CompressionLevel() != 9 {
		t.Errorf("compression level = %d", c.Package.CompressionLevel())
	}
}

func TestQualityForNestedPath(t *testing.T) {
	c := config.Default()
	if q := c.Avif.QualityForPath("pictures/Scene1.png"); q != 75 {
		t.Errorf("pictures/Scene1.png = %d, want 75", q)
	}
	if q := c.Avif.QualityForPath("ui/Portraits/Face.png"); q != 100 {
		t.Errorf("ui/Portraits = %d, want 100", q)
	}
	if q := c.Avif.QualityForPath("system/Window.png"); q != 100 {
		t.Errorf("system = %d", q)
	}
}

func TestLoadOverridesAndRoundtrip(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "mvforge.toml")
	src := `
[avif]
default_quality = 90
effort = 6
[avif.folders]
pictures = 85
battlebacks = 60

[prune]
enabled = false

[package]
compression = "fast"
`
	if err := os.WriteFile(path, []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	c, err := config.Load(path)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if c.Avif.QualityFor("pictures") != 85 {
		t.Errorf("pictures = %d, want 85", c.Avif.QualityFor("pictures"))
	}
	if c.Avif.QualityFor("battlebacks") != 60 {
		t.Errorf("battlebacks = %d, want 60", c.Avif.QualityFor("battlebacks"))
	}
	if c.Avif.QualityFor("tilesets") != 90 {
		t.Errorf("tilesets = %d, want 90 (default)", c.Avif.QualityFor("tilesets"))
	}
	if c.Prune.Enabled {
		t.Error("prune should be disabled")
	}
	if c.Package.CompressionLevel() != 3 {
		t.Errorf("level = %d, want 3 (fast)", c.Package.CompressionLevel())
	}
	// error log keeps default true
	if !c.ErrorLog.Enabled {
		t.Error("error_log.enabled should default to true")
	}

	// Roundtrip: save and reload.
	if err := config.Save(filepath.Join(dir, "out.toml"), c); err != nil {
		t.Fatalf("Save: %v", err)
	}
	c2, err := config.Load(filepath.Join(dir, "out.toml"))
	if err != nil {
		t.Fatalf("Load(saved): %v", err)
	}
	if c2.Avif.QualityFor("pictures") != 85 || c2.Avif.Effort != 6 || c2.Package.Compression != "fast" {
		t.Errorf("roundtrip mismatch: %+v", c2)
	}
}

func TestLoadMissingFileGivesDefaults(t *testing.T) {
	c, err := config.Load(filepath.Join(t.TempDir(), "nope.toml"))
	if err != nil {
		t.Fatalf("Load(missing): %v", err)
	}
	if !c.Avif.Enabled {
		t.Error("avif should be enabled by default")
	}
}

func TestValidateRejectsBadValues(t *testing.T) {
	c := config.Default()
	c.Avif.DefaultQuality = 150
	if err := c.Validate(); err == nil {
		t.Error("expected error for quality 150")
	}
	c = config.Default()
	c.Avif.Folders["../evil"] = 50
	if err := c.Validate(); err == nil {
		t.Error("expected error for folder traversal")
	}
	c = config.Default()
	c.Package.Compression = "mega"
	if err := c.Validate(); err == nil {
		t.Error("expected error for bad compression")
	}
}
