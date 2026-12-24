package rpgmvcrypt

import (
	"bytes"
	"context"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// clave de prueba (la del juego Aberrant Lifeform Report, md5 de "")
const testKeyHex = "d41d8cd98f00b204e9800998ecf8427e"

var pngBytes = append([]byte{0x89, 0x50, 0x4E, 0x47, 0x0D, 0x0A, 0x1A, 0x0A,
	0x00, 0x00, 0x00, 0x0D, 0x49, 0x48, 0x44, 0x52}, // IHDR
	bytes.Repeat([]byte{0xAB, 0xCD, 0x12}, 64)...) // resto del archivo

func mustKey(t *testing.T) Key {
	t.Helper()
	k, err := ParseKey(testKeyHex)
	if err != nil {
		t.Fatal(err)
	}
	return k
}

func TestParseKey(t *testing.T) {
	if _, err := ParseKey(testKeyHex); err != nil {
		t.Fatalf("clave válida rechazada: %v", err)
	}
	if _, err := ParseKey("abc"); err == nil {
		t.Fatal("se aceptó una clave corta")
	}
	if _, err := ParseKey("zz" + testKeyHex[2:]); err == nil {
		t.Fatal("se aceptó hex inválido")
	}
	if _, err := ParseKey(strings.ToUpper(testKeyHex)); err != nil {
		t.Fatalf("se rechazó hex en mayúsculas: %v", err)
	}
}

func TestHeaderMatchesEngineSpec(t *testing.T) {
	// SIGNATURE "5250474d56000000" + VER "000301" + REMAIN "0000000000"
	// (Decrypter de js/rpg_core.js, MV 1.6.1)
	want, err := hex.DecodeString("5250474d56000000" + "000301" + "0000000000")
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(Header, want) {
		t.Fatalf("cabecera incorrecta: %s", hex.EncodeToString(Header))
	}
}

func TestEncryptDecryptRoundTrip(t *testing.T) {
	k := mustKey(t)
	enc := Encrypt(pngBytes, k)
	if !bytes.Equal(enc[:HeaderLength], Header) {
		t.Fatal("el archivo encriptado no empieza con la cabecera RPGMV")
	}
	// los primeros 16 bytes del cuerpo deben ser el XOR de los originales
	for i := 0; i < HeaderLength; i++ {
		if got := enc[HeaderLength+i]; got != pngBytes[i]^k[i] {
			t.Fatalf("XOR incorrecto en el byte %d: got %#02x want %#02x", i, got, pngBytes[i]^k[i])
		}
	}
	// el resto va en claro
	if !bytes.Equal(enc[HeaderLength+HeaderLength:], pngBytes[HeaderLength:]) {
		t.Fatal("el cuerpo después del byte 32 se alteró")
	}
	dec, err := Decrypt(enc, k)
	if err != nil {
		t.Fatalf("Decrypt: %v", err)
	}
	if !bytes.Equal(dec, pngBytes) {
		t.Fatal("el round-trip no restauró el PNG original")
	}
}

func TestDecryptRejectsBadHeader(t *testing.T) {
	k := mustKey(t)
	bad := append([]byte("NOPE_16_BYTES___x"), pngBytes...)
	if _, err := Decrypt(bad, k); err == nil {
		t.Fatal("se descifró un archivo con cabecera inválida")
	}
	short := pngBytes[:8]
	if _, err := Decrypt(short, k); err == nil {
		t.Fatal("se descifró un archivo demasiado corto")
	}
}

func TestDecryptWrongKeyDetectedByMagic(t *testing.T) {
	k := mustKey(t)
	k[0] ^= 0xFF
	enc := Encrypt(pngBytes, mustKey(t))
	if _, err := ConvertBytes(enc, ".rpgmvp", DecryptMode, k); err == nil {
		t.Fatal("una clave incorrecta no se detectó vía magia del formato plano")
	}
}

func TestConvertFileValidatesPlainMagicOnEncrypt(t *testing.T) {
	dir := t.TempDir()
	k := mustKey(t)
	src := filepath.Join(dir, "f.png")
	if err := os.WriteFile(src, []byte("esto no es un png"), 0o644); err != nil {
		t.Fatal(err)
	}
	err := ConvertFile(src, filepath.Join(dir, "f.rpgmvp"), EncryptMode, k)
	if err == nil || !strings.Contains(err.Error(), "no parece un .png válido") {
		t.Fatalf("se encriptó basura sin quejarse: %v", err)
	}
}

func writeProject(t *testing.T, root string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(root, "img", "pictures"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "audio", "bgm"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "data"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "img", "pictures", "A.png"), pngBytes, 0o644); err != nil {
		t.Fatal(err)
	}
	ogg := append([]byte("OggS"), bytes.Repeat([]byte{0x01}, 40)...)
	if err := os.WriteFile(filepath.Join(root, "audio", "bgm", "B.ogg"), ogg, 0o644); err != nil {
		t.Fatal(err)
	}
	sys := `{"encryptionKey":"` + testKeyHex + `","hasEncryptedImages":true,"hasEncryptedAudio":true,"gameTitle":"t"}`
	if err := os.WriteFile(filepath.Join(root, "data", "System.json"), []byte(sys), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestLoadKeyAndRunDecryptEncrypt(t *testing.T) {
	root := t.TempDir()
	writeProject(t, root)

	k, err := LoadKey(root)
	if err != nil {
		t.Fatalf("LoadKey: %v", err)
	}
	if k != mustKey(t) {
		t.Fatal("la clave cargada no coincide")
	}

	// encrypt: los assets planos pasan a formato RPGMV y System.json
	// declara hasEncrypted* = true
	st, err := Run(context.Background(), Options{
		Root: root, Mode: EncryptMode, Key: k, RemoveSource: true, UpdateSystem: true,
	})
	if err != nil {
		t.Fatalf("Run encrypt: %v", err)
	}
	if st.Scanned != 2 || st.Converted != 2 || st.Failed != 0 {
		t.Fatalf("stats encrypt: %+v", st)
	}
	enc, err := os.ReadFile(filepath.Join(root, "img", "pictures", "A.rpgmvp"))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(enc[:HeaderLength], Header) {
		t.Fatal("el .rpgmvp no empieza con la cabecera RPGMV")
	}
	for i := 0; i < HeaderLength; i++ {
		if got := enc[HeaderLength+i]; got != pngBytes[i]^k[i] {
			t.Fatalf("XOR incorrecto en el byte %d: got %#02x want %#02x", i, got, pngBytes[i]^k[i])
		}
	}
	sys, _ := LoadSystem(root)
	if !sys.HasEncryptedImages || !sys.HasEncryptedAudio {
		t.Fatal("las banderas no se pusieron a true tras encrypt")
	}

	// idempotencia: una segunda pasada no encuentra archivos planos que
	// convertir (solo quedan los .rpgmvp/.rpgmvo recién creados)
	st2, err := Run(context.Background(), Options{Root: root, Mode: EncryptMode, Key: k})
	if err != nil {
		t.Fatalf("Run encrypt 2: %v", err)
	}
	if st2.Scanned != 0 || st2.Converted != 0 {
		t.Fatalf("stats segunda pasada: %+v", st2)
	}

	// decrypt: vuelve a png/ogg byte a byte y las banderas a false
	st3, err := Run(context.Background(), Options{
		Root: root, Mode: DecryptMode, Key: k, RemoveSource: true, UpdateSystem: true,
	})
	if err != nil {
		t.Fatalf("Run decrypt: %v", err)
	}
	if st3.Scanned != 2 || st3.Converted != 2 || st3.Failed != 0 {
		t.Fatalf("stats decrypt: %+v", st3)
	}
	for _, p := range []string{"img/pictures/A.png", "audio/bgm/B.ogg"} {
		if _, err := os.Stat(filepath.Join(root, p)); err != nil {
			t.Fatalf("falta %s tras decrypt: %v", p, err)
		}
	}
	for _, p := range []string{"img/pictures/A.rpgmvp", "audio/bgm/B.rpgmvo"} {
		if _, err := os.Stat(filepath.Join(root, p)); !os.IsNotExist(err) {
			t.Fatalf("el original %s no se borró", p)
		}
	}
	sys, _ = LoadSystem(root)
	if sys.HasEncryptedImages || sys.HasEncryptedAudio {
		t.Fatal("las banderas no volvieron a false tras decrypt")
	}
	restored, err := os.ReadFile(filepath.Join(root, "img", "pictures", "A.png"))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(restored, pngBytes) {
		t.Fatal("el contenido restaurado difiere del original")
	}
}

// v0.16: falso cifrado — un .ogg_ cuyo cuerpo ya es OGG plano (autor que
// renombró sin cifrar). ConvertBytes debe devolverlo tal cual, no XOR-earlo.
func TestFakeEncryptedPassthrough(t *testing.T) {
	ogg := []byte("OggS" + "\x00\x02\x00\x00fake-ogg-body-32-bytes-ok!!")
	k := Key{}
	out, err := ConvertBytes(ogg, ".ogg_", DecryptMode, k)
	if err != nil {
		t.Fatalf("falso cifrado debería pasar tal cual: %v", err)
	}
	if string(out) != string(ogg) {
		t.Fatalf("el cuerpo cambió: %q", out[:8])
	}
}
