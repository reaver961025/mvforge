package avifconv_test

import (
	"context"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"github.com/reaver961025/mvforge/pkg/avifconv"
)

// TestRealVendoredAvifenc exercises the real vendored avifenc bundle when it
// is present (repo layout third_party/avifenc/linux-amd64), converting a
// generated PNG and validating the AVIF magic bytes.
func TestRealVendoredAvifenc(t *testing.T) {
	if testing.Short() {
		t.Skip("short mode")
	}
	// locate repo root (…/mvforge) from this package dir
	dir, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("MVFORGE_THIRD_PARTY", filepath.Join(dir, "third_party"))
	b, err := avifconv.Find("linux", "amd64")
	if err != nil {
		t.Skipf("bundle vendored no disponible: %v", err)
	}
	if ver, err := b.Version(context.Background()); err != nil {
		t.Fatalf("avifenc del bundle no ejecuta en este sistema: %v", err)
	} else {
		t.Logf("avifenc vendored: %s", ver)
	}

	// generate a real PNG (64x64 gradient)
	src := filepath.Join(t.TempDir(), "grad.png")
	f, err := os.Create(src)
	if err != nil {
		t.Fatal(err)
	}
	img := image.NewNRGBA(image.Rect(0, 0, 64, 64))
	for y := 0; y < 64; y++ {
		for x := 0; x < 64; x++ {
			img.SetNRGBA(x, y, *nrgba(byte(x*4), byte(y*4), 200, 255))
		}
	}
	if err := png.Encode(f, img); err != nil {
		t.Fatal(err)
	}
	f.Close()

	dst := filepath.Join(t.TempDir(), "grad.avif")
	if err := b.Convert(context.Background(), src, dst, avifconv.Options{Quality: 95, Effort: 6}); err != nil {
		t.Fatalf("Convert real: %v", err)
	}
	data, err := os.ReadFile(dst)
	if err != nil {
		t.Fatal(err)
	}
	// AVIF: ftyp box with brand avif
	if len(data) < 12 || string(data[4:8]) != "ftyp" {
		t.Fatalf("no es un AVIF válido: header=%v", data[:12])
	}
	st, _ := os.Stat(dst)
	if st.Size() == 0 {
		t.Fatal("avif vacío")
	}
	t.Logf("64x64 png -> avif: %d bytes", st.Size())
}

func nrgba(r, g, b, a byte) *image.NRGBA {
	return &image.NRGBA{R: r, G: g, B: b, A: a}
}
