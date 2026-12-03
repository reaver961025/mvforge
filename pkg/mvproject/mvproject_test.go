package mvproject_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/reaver961025/mvforge/internal/fixture"
	"github.com/reaver961025/mvforge/pkg/mvproject"
)

func TestDetectDirectLayout(t *testing.T) {
	m := fixture.New(t.TempDir())
	p, err := mvproject.Detect(m.Root)
	if err != nil {
		t.Fatalf("Detect: %v", err)
	}
	if p.Root != m.Root {
		t.Errorf("Root = %q, want %q", p.Root, m.Root)
	}
	if p.Title != "Mini Quest" {
		t.Errorf("Title = %q, want Mini Quest", p.Title)
	}
	if p.Width != 816 || p.Height != 624 {
		t.Errorf("window = %dx%d, want 816x624", p.Width, p.Height)
	}
	if p.Icon != "icon/icon.png" {
		t.Errorf("Icon = %q", p.Icon)
	}
}

func TestDetectWWWLayout(t *testing.T) {
	dir := t.TempDir()
	m := fixture.New(dir)
	outer := filepath.Join(dir, "deploy")
	if err := os.MkdirAll(outer, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(m.Root, filepath.Join(outer, "www")); err != nil {
		t.Fatal(err)
	}
	p, err := mvproject.Detect(outer)
	if err != nil {
		t.Fatalf("Detect: %v", err)
	}
	if filepath.Base(p.Root) != "www" {
		t.Errorf("Root = %q, want .../www", p.Root)
	}
}

func TestDetectRejectsNonProject(t *testing.T) {
	if _, err := mvproject.Detect(t.TempDir()); err == nil {
		t.Fatal("expected error for empty dir")
	}
}

func TestFileLists(t *testing.T) {
	m := fixture.New(t.TempDir())
	p, err := mvproject.Detect(m.Root)
	if err != nil {
		t.Fatal(err)
	}
	if got := len(p.Images()); got != 7 {
		t.Errorf("Images() = %d files, want 7", got)
	}
	if got := len(p.DataFiles()); got != 3 {
		t.Errorf("DataFiles() = %d, want 3", got)
	}
	if got := len(p.JSFiles()); got != 6 {
		t.Errorf("JSFiles() = %d, want 6 (main, managers, core, plugins.js, 2 plugins)", got)
	}
	if got := len(p.Audio()); got != 3 {
		t.Errorf("Audio() = %d, want 3", got)
	}
}

func TestPluginNames(t *testing.T) {
	m := fixture.New(t.TempDir())
	p, err := mvproject.Detect(m.Root)
	if err != nil {
		t.Fatal(err)
	}
	names := p.PluginNames()
	want := []string{"Community_Basic", "SomePlugin"}
	if len(names) != len(want) {
		t.Fatalf("PluginNames() = %v", names)
	}
	for i := range want {
		if names[i] != want[i] {
			t.Errorf("PluginNames()[%d] = %q, want %q", i, names[i], want[i])
		}
	}
	if !p.HasPlugin("SomePlugin") || p.HasPlugin("Nope") {
		t.Error("HasPlugin misbehaves")
	}
}

func TestSubdirsSorted(t *testing.T) {
	m := fixture.New(t.TempDir())
	dirs := mvproject.Subdirs(filepath.Join(m.Root, "img"))
	want := []string{"characters", "pictures", "system", "tilesets"}
	if len(dirs) != len(want) {
		t.Fatalf("Subdirs = %v", dirs)
	}
	for i := range want {
		if dirs[i] != want[i] {
			t.Errorf("Subdirs[%d] = %q, want %q", i, dirs[i], want[i])
		}
	}
}
