package convcache_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/reaver961025/mvforge/pkg/convcache"
)

func writeTmp(t *testing.T, dir, name, content string) string {
	t.Helper()
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestCachePutGetRoundTrip(t *testing.T) {
	root := t.TempDir()
	c, err := convcache.Open(root)
	if err != nil {
		t.Fatal(err)
	}
	src := writeTmp(t, t.TempDir(), "x.avif", "AVIFDATA")
	k := convcache.Key{Kind: "avif", SrcHash: "deadbeef", Params: "q=80;e=5", Encoder: "1.0.0"}
	if err := c.Put(k, src, "Scene1.png"); err != nil {
		t.Fatalf("Put: %v", err)
	}
	hit, err := c.Get(k)
	if err != nil || hit == "" {
		t.Fatalf("Get: %q err=%v — debía ser un hit", hit, err)
	}
	b, _ := os.ReadFile(hit)
	if string(b) != "AVIFDATA" {
		t.Errorf("contenido del caché corrupto: %q", b)
	}
	// el original no se movió (Put copia, nunca mueve)
	if _, err := os.Stat(src); err != nil {
		t.Errorf("Put no debe mover el original: %v", err)
	}
	// otra clave = miss
	if hit2, _ := c.Get(convcache.Key{Kind: "avif", SrcHash: "otro", Params: "q=80;e=5", Encoder: "1.0.0"}); hit2 != "" {
		t.Errorf("clave distinta debía ser miss, got %q", hit2)
	}
	// mismo contenido, otros parámetros = miss (control fino: nunca reusa
	// una conversión hecha con otros ajustes)
	if hit3, _ := c.Get(convcache.Key{Kind: "avif", SrcHash: "deadbeef", Params: "q=90;e=5", Encoder: "1.0.0"}); hit3 != "" {
		t.Errorf("parámetros distintos debía ser miss, got %q", hit3)
	}
}

func TestCacheDirLivesInProject(t *testing.T) {
	root := t.TempDir()
	c, err := convcache.Open(root)
	if err != nil {
		t.Fatal(err)
	}
	if c.Dir() != filepath.Join(root, ".mvforge-cache") {
		t.Errorf("Dir = %s", c.Dir())
	}
	for _, sub := range []string{"avif", "audio"} {
		if st, err := os.Stat(filepath.Join(c.Dir(), sub)); err != nil || !st.IsDir() {
			t.Errorf("falta %s en el caché", sub)
		}
	}
}

func TestKeyStable(t *testing.T) {
	k1 := convcache.Key{Kind: "avif", SrcHash: "h", Params: "p", Encoder: "e"}
	k2 := convcache.Key{Kind: "avif", SrcHash: "h", Params: "p", Encoder: "e"}
	if k1.String() != k2.String() || k1.String() == "" || len(k1.String()) < 32 {
		t.Errorf("clave inestable o vacía: %q vs %q", k1.String(), k2.String())
	}
	k3 := convcache.Key{Kind: "opus", SrcHash: "h", Params: "p", Encoder: "e"}
	if k3.String() == k1.String() {
		t.Error("kinds distintos deben producir claves distintas")
	}
}

func TestHashFile(t *testing.T) {
	dir := t.TempDir()
	p := writeTmp(t, dir, "f.bin", "contenido estable")
	h1, err := convcache.HashFile(p)
	if err != nil {
		t.Fatal(err)
	}
	h2, _ := convcache.HashFile(p)
	if h1 != h2 || len(h1) != 64 {
		t.Errorf("hash inestable: %q vs %q", h1, h2)
	}
	writeTmp(t, dir, "g.bin", "contenido distinto")
	h3, _ := convcache.HashFile(filepath.Join(dir, "g.bin"))
	if h3 == h1 {
		t.Error("contenidos distintos deben hashear distinto")
	}
}

func TestPruneOrphans(t *testing.T) {
	root := t.TempDir()
	c, _ := convcache.Open(root)
	// entrada legítima
	src := writeTmp(t, root, "s.avif", "data")
	k := convcache.Key{Kind: "avif", SrcHash: "h", Params: "p", Encoder: "e"}
	if err := c.Put(k, src, "x.png"); err != nil {
		t.Fatal(err)
	}
	// huérfana: .avif sin .json de ficha
	avifDir := filepath.Join(root, ".mvforge-cache", "avif")
	if err := os.WriteFile(filepath.Join(avifDir, "orphan.avif"), []byte("basura"), 0o644); err != nil {
		t.Fatal(err)
	}
	freed := c.Prune()
	if freed != int64(len("basura")) {
		t.Errorf("Prune liberó %d, queríamos 7 (solo el huérfano)", freed)
	}
	if _, err := os.Stat(filepath.Join(avifDir, "orphan.avif")); !os.IsNotExist(err) {
		t.Error("el huérfano debía eliminarse")
	}
	if hit, _ := c.Get(k); hit == "" {
		t.Error("la entrada legítima debe sobrevivir al Prune")
	}
}

func TestSizeBytes(t *testing.T) {
	root := t.TempDir()
	c, _ := convcache.Open(root)
	if got := c.SizeBytes(); got != 0 {
		t.Errorf("caché vacío = %d, queríamos 0", got)
	}
	src := writeTmp(t, root, "s.ogg", "0123456789")
	k := convcache.Key{Kind: "opus", SrcHash: "h", Params: "br=96", Encoder: "opusenc"}
	if err := c.Put(k, src, "x.wav"); err != nil {
		t.Fatal(err)
	}
	if got := c.SizeBytes(); got != 10 {
		t.Errorf("SizeBytes = %d, queríamos 10", got)
	}
}
