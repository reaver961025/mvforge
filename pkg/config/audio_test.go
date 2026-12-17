package config_test

import (
	"strings"
	"testing"

	"github.com/reaver961025/mvforge/pkg/config"
)

func TestAudioFormatAliasesAndValidation(t *testing.T) {
	good := map[string]string{
		"":        "",
		"keep":    "",
		"opus":    "opus",
		"OGG":     "vorbis",
		"ogg":     "vorbis",
		"m4a":     "aac",
		" vorbis": "vorbis",
	}
	for in, want := range good {
		c := config.Default()
		c.Audio.Format = in
		if err := c.Validate(); err != nil {
			t.Errorf("format %q debería ser válido: %v", in, err)
			continue
		}
		if c.Audio.Format != want {
			t.Errorf("format %q normalizado a %q; want %q", in, c.Audio.Format, want)
		}
	}
	for _, bad := range []string{"wma", "flac", "opus2", "keeep"} {
		c := config.Default()
		c.Audio.Format = bad
		if err := c.Validate(); err == nil {
			t.Errorf("format %q debería rechazarse", bad)
		}
	}
}

func TestAudioBitrateBounds(t *testing.T) {
	for _, ok := range []int{0, 8, 48, 64, 96, 512} {
		c := config.Default()
		c.Audio.Bitrate = ok
		if err := c.Validate(); err != nil {
			t.Errorf("bitrate %d debería ser válido: %v", ok, err)
		}
	}
	for _, bad := range []int{-1, 1, 7, 513, 1000} {
		c := config.Default()
		c.Audio.Bitrate = bad
		if err := c.Validate(); err == nil {
			t.Errorf("bitrate %d debería rechazarse", bad)
		}
	}
}

func TestAudioKeepExtsNormalization(t *testing.T) {
	c := config.Default()
	c.Audio.KeepExts = []string{"ogg", ".M4A", "mp3"}
	if err := c.Validate(); err != nil {
		t.Fatalf("keep_exts válido: %v", err)
	}
	want := []string{".ogg", ".m4a", ".mp3"}
	if strings.Join(c.Audio.KeepExts, ",") != strings.Join(want, ",") {
		t.Errorf("keep_exts normalizado: got %v want %v", c.Audio.KeepExts, want)
	}

	c2 := config.Default()
	c2.Audio.KeepExts = []string{"exe"}
	if err := c2.Validate(); err == nil {
		t.Error("keep_exts con extensión no-audio debería rechazarse")
	}
}

// TestAudioConfigRoundTrip: la TOML sobrevive a Save/Load con los campos v0.14.
func TestAudioConfigRoundTrip(t *testing.T) {
	c := config.Default()
	c.Audio.Format = "opus"
	c.Audio.Bitrate = 48
	c.Audio.KeepExts = []string{".ogg", ".m4a"}
	p := t.TempDir() + "/mvforge.toml"
	if err := config.Save(p, c); err != nil {
		t.Fatal(err)
	}
	got, err := config.Load(p)
	if err != nil {
		t.Fatal(err)
	}
	if got.Audio.Format != "opus" || got.Audio.Bitrate != 48 || len(got.Audio.KeepExts) != 2 {
		t.Errorf("round-trip [audio]: %+v", got.Audio)
	}
}
