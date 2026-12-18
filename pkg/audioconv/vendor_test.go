package audioconv

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"testing"
)

// TestAssembleVendored ejercita el reensamblado de los trozos .partNN
// vendorizados (v0.14.1) con datos falsos: ensambla y verifica contra el
// SHA256SUMS, reusa el caché en la segunda llamada y detecta trozos corruptos.
func TestAssembleVendored(t *testing.T) {
	root := t.TempDir()
	sub := filepath.Join(root, "audioconv")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	payload := []byte("ffmpeg-fake-binario-de-prueba-para-el-test")
	// dos trozos para probar la concatenación en orden
	write := func(name string, b []byte) {
		if err := os.WriteFile(filepath.Join(sub, name), b, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	write("ffmpeg.part00", payload[:10])
	write("ffmpeg.part01", payload[10:])
	sum := sha256.Sum256(payload)
	if err := os.WriteFile(filepath.Join(sub, "SHA256SUMS"),
		[]byte(hex.EncodeToString(sum[:])+"  ffmpeg\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	t.Setenv("MVFORGE_THIRD_PARTY", root)
	// caché aislado para no tocar el del usuario
	t.Setenv("XDG_CACHE_HOME", t.TempDir())

	got, err := assembleVendored("audioconv", "ffmpeg")
	if err != nil {
		t.Fatalf("assemble: %v", err)
	}
	b, err := os.ReadFile(got)
	if err != nil {
		t.Fatal(err)
	}
	if string(b) != string(payload) {
		t.Fatal("contenido reensamblado incorrecto")
	}

	// idempotente: la segunda llamada reutiliza el binario del caché
	got2, err := assembleVendored("audioconv", "ffmpeg")
	if err != nil || got2 != got {
		t.Fatalf("reuso del caché falló: %v, %v", got2, err)
	}

	// findAt resuelve el fallback ensamblado como encoder ffmpeg
	e, err := findAt("audioconv", "ffmpeg")
	if err != nil {
		t.Fatalf("findAt con trozos: %v", err)
	}
	if e.Kind != "ffmpeg" {
		t.Fatalf("kind = %q, quiero ffmpeg", e.Kind)
	}

	// trozos corruptos → error por sha256 (limpiando el caché bueno primero)
	if err := os.Remove(got); err != nil {
		t.Fatal(err)
	}
	write("ffmpeg.part01", []byte("CORRUPTO"))
	if _, err := assembleVendored("audioconv", "ffmpeg"); err == nil {
		t.Fatal("se esperaba error de sha256 con trozos corruptos")
	}
}
