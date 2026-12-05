package packager_test

import (
	"archive/zip"
	"os"
	"path/filepath"
	"testing"

	"github.com/reaver961025/mvforge/internal/fixture"
	"github.com/reaver961025/mvforge/pkg/packager"
)

// setThirdParty apunta MVFORGE_THIRD_PARTY al repo para usar el 7zz vendido.
func setThirdParty(t *testing.T) {
	t.Helper()
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, "third_party", "7zz", "7zz")); err != nil {
		t.Skipf("7zz vendido no disponible: %v", err)
	}
	t.Setenv("MVFORGE_THIRD_PARTY", filepath.Join(root, "third_party"))
}

func TestCompressZipWebRoot(t *testing.T) {
	setThirdParty(t)
	m := fixture.New(t.TempDir())
	out := filepath.Join(t.TempDir(), "My_Game-web.zip")
	if _, err := packager.CompressZip(m.Root, out, 9); err != nil {
		t.Fatalf("CompressZip: %v", err)
	}
	st, err := os.Stat(out)
	if err != nil || st.Size() == 0 {
		t.Fatalf("zip no creado o vacío: %v %v", st, err)
	}
	zr, err := zip.OpenReader(out)
	if err != nil {
		t.Fatalf("abrir zip: %v", err)
	}
	defer zr.Close()

	var haveIndex, haveMain bool
	for _, f := range zr.File {
		switch f.Name {
		case "index.html":
			haveIndex = true
		case "js/main.js":
			haveMain = true
		case "taurin", "start.sh":
			t.Errorf("el zip web no debe contener runtime ni launchers: %s", f.Name)
		}
	}
	if !haveIndex {
		t.Fatalf("index.html no está en la raíz del zip: %v", fileNames(zr))
	}
	if !haveMain {
		t.Fatalf("js/main.js no está en el zip: %v", fileNames(zr))
	}
}

func TestCompressZipRequiresWebRoot(t *testing.T) {
	dir := t.TempDir() // sin index.html
	out := filepath.Join(dir, "x.zip")
	if _, err := packager.CompressZip(dir, out, 9); err == nil {
		t.Fatal("se esperaba error sin index.html en la raíz")
	}
}

func TestWebRootCheck(t *testing.T) {
	m := fixture.New(t.TempDir())
	if w := packager.WebRootCheck(m.Root); len(w) != 0 {
		t.Fatalf("fixture limpio con avisos: %v", w)
	}
	// rutas absolutas
	if err := os.WriteFile(filepath.Join(m.Root, "index.html"),
		[]byte(`<html><script src="/js/plugins.js"></script></html>`), 0o644); err != nil {
		t.Fatal(err)
	}
	w := packager.WebRootCheck(m.Root)
	if len(w) == 0 {
		t.Fatal("se esperaba aviso por rutas absolutas")
	}
	// http:// (mixed content)
	if err := os.WriteFile(filepath.Join(m.Root, "index.html"),
		[]byte(`<html><a href="http://example.com">x</a></html>`), 0o644); err != nil {
		t.Fatal(err)
	}
	w = packager.WebRootCheck(m.Root)
	if len(w) == 0 {
		t.Fatal("se esperaba aviso por URL http://")
	}
}

func fileNames(zr *zip.ReadCloser) []string {
	var out []string
	for _, f := range zr.File {
		out = append(out, f.Name)
	}
	return out
}
