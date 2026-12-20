// Test del cifrado MZ: las extensiones del Spec (.png_/.ogg_/.m4a_) con el
// mismo algoritmo RPGMV (verificado contra rmmz_core.js y un juego real
// cuya clave era la default d41d8cd9…).
package rpgmvcrypt_test

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/reaver961025/mvforge/internal/fixture"
	"github.com/reaver961025/mvforge/pkg/engine"
	"github.com/reaver961025/mvforge/pkg/rpgmvcrypt"
)

// La misma clave default que usa el juego real (SHA-256 de cadena vacía).
const testKeyHex = "d41d8cd98f00b204e9800998ecf8427e"

func pngMagic() []byte { return []byte{0x89, 0x50, 0x4E, 0x47, 0x0D, 0x0A, 0x1A, 0x0A} }

// TestMZDecryptDecryptsPngUnderscore: img/Window.png_ → img/Window.png con
// magia PNG y banderas System.json a false.
func TestMZDecryptDecryptsPngUnderscore(t *testing.T) {
	m := fixture.NewMZ(t.TempDir())
	sysPath := filepath.Join(m.Root, "data", "System.json")

	// cifrar manualmente como hace el editor MZ: Window.png → Window.png_
	src, err := os.ReadFile(filepath.Join(m.Root, "img", "system", "Window.png"))
	if err != nil {
		t.Fatal(err)
	}
	k, err := rpgmvcrypt.ParseKey(testKeyHex)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(m.Root, "img", "system", "Window.png_"),
		rpgmvcrypt.Encrypt(src, k), 0o644); err != nil {
		t.Fatal(err)
	}
	// el editor MZ sustituye el plano por el cifrado: quitar el .png para
	// que el destino del decrypt no exista aún
	if err := os.Remove(filepath.Join(m.Root, "img", "system", "Window.png")); err != nil {
		t.Fatal(err)
	}

	st, err := rpgmvcrypt.Run(context.Background(), rpgmvcrypt.Options{
		Root: m.Root, Mode: rpgmvcrypt.DecryptMode, Key: k,
		Engine: engine.Get(engine.MZ), RemoveSource: true, UpdateSystem: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if st.Converted == 0 || st.Failed != 0 {
		t.Fatalf("stats = %+v", st)
	}
	// el .png_ desapareció y el .png existe con la magia correcta
	if _, err := os.Stat(filepath.Join(m.Root, "img", "system", "Window.png_")); !os.IsNotExist(err) {
		t.Error("el original .png_ sigue presente con RemoveSource")
	}
	out, err := os.ReadFile(filepath.Join(m.Root, "img", "system", "Window.png"))
	if err != nil {
		t.Fatal(err)
	}
	if string(out[:8]) != string(pngMagic()) {
		t.Errorf("el descifrado no es un PNG válido: %x", out[:8])
	}
	// banderas System.json a false
	sys, _ := os.ReadFile(sysPath)
	if strings.Contains(string(sys), `"hasEncryptedImages":true`) {
		t.Error("hasEncryptedImages sigue a true tras UpdateSystem")
	}
}

// TestMVDecryptStillUsesRpgmvp: sin Engine (o con el Spec MV) las
// extensiones siguen siendo .rpgmvp — compatibilidad MV intacta.
func TestMVDecryptStillUsesRpgmvp(t *testing.T) {
	m := fixture.New(t.TempDir())
	k, err := rpgmvcrypt.ParseKey(testKeyHex)
	if err != nil {
		t.Fatal(err)
	}
	src, err := os.ReadFile(filepath.Join(m.Root, "img", "system", "Window.png"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(m.Root, "img", "system", "Window.rpgmvp"),
		rpgmvcrypt.Encrypt(src, k), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(m.Root, "img", "system", "Window.png")); err != nil {
		t.Fatal(err)
	}
	st, err := rpgmvcrypt.Run(context.Background(), rpgmvcrypt.Options{
		Root: m.Root, Mode: rpgmvcrypt.DecryptMode, Key: k,
		Engine: engine.Get(engine.MV), RemoveSource: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if st.Converted == 0 {
		t.Fatalf("stats = %+v (el .rpgmvp MV no se convirtió)", st)
	}
	if _, err := os.Stat(filepath.Join(m.Root, "img", "system", "Window.png")); err != nil {
		t.Error("Window.png no existe tras el descifrado MV")
	}
}
