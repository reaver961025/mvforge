package convcache

import (
	"os"
	"path/filepath"
	"testing"
)

func TestResolveDirNeverInsideGameTree(t *testing.T) {
	// root clásico <repo>/www: el caché va al padre (fuera del árbol)
	got := ResolveDir("/data/games/quest/www", "")
	if want := "/data/games/quest/.mvforge-cache"; got != want {
		t.Errorf("ResolveDir(www) = %q, want %q", got, want)
	}
	// root directo (index.html en la raíz): también fuera del árbol
	got = ResolveDir("/data/games/quest", "")
	if want := "/data/games/.mvforge-cache"; got != want {
		t.Errorf("ResolveDir(direct) = %q, want %q", got, want)
	}
}

func TestResolveDirOverrides(t *testing.T) {
	// config gana a todo
	got := ResolveDir("/data/games/quest/www", "/srv/cache")
	if got != "/srv/cache" {
		t.Errorf("config cache_dir = %q, want /srv/cache", got)
	}
	// cache_dir relativo se resuelve contra el root del juego
	got = ResolveDir("/data/games/quest/www", "cache")
	if want := "/data/games/quest/www/cache"; got != want {
		t.Errorf("rel cache_dir = %q, want %q", got, want)
	}
	// env MVFORGE_CACHE_DIR cuando no hay config
	t.Setenv(EnvCacheDir, "/tmp/mvf-cache-env")
	got = ResolveDir("/data/games/quest/www", "")
	if got != "/tmp/mvf-cache-env" {
		t.Errorf("env cache dir = %q, want /tmp/mvf-cache-env", got)
	}
}

func TestOpenRootCreatesSubdirs(t *testing.T) {
	root := filepath.Join(t.TempDir(), "cache")
	c, err := OpenRoot(root)
	if err != nil {
		t.Fatal(err)
	}
	if c.Dir() != root {
		t.Errorf("Dir() = %q, want %q", c.Dir(), root)
	}
	for _, sub := range []string{"avif", "audio"} {
		if st, err := os.Stat(filepath.Join(root, sub)); err != nil || !st.IsDir() {
			t.Errorf("subdir %s missing: %v", sub, err)
		}
	}
}
