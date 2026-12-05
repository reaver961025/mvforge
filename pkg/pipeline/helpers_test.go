package pipeline_test

import (
	"bytes"
	"encoding/binary"
	"os"
	"path/filepath"
	"testing"

	"github.com/reaver961025/mvforge/pkg/audioconv"
)

func audioconvFind() (*audioconv.Encoder, error) {
	return audioconv.Find()
}

// setThirdParty apunta MVFORGE_THIRD_PARTY al repo (expone el 7zz vendido
// para el empaquetado y el avifenc si existe).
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

// wavBytes genera un WAV PCM 8-bit mono de n segundos (válido para ffmpeg).
func wavBytes(seconds float64) []byte {
	const rate = 8000
	n := int(rate * seconds)
	buf := bytes.NewBuffer(nil)
	buf.WriteString("RIFF")
	_ = binary.Write(buf, binary.LittleEndian, uint32(36+n))
	buf.WriteString("WAVEfmt ")
	_ = binary.Write(buf, binary.LittleEndian, uint32(16))
	_ = binary.Write(buf, binary.LittleEndian, uint16(1)) // PCM
	_ = binary.Write(buf, binary.LittleEndian, uint16(1)) // mono
	_ = binary.Write(buf, binary.LittleEndian, uint32(rate))
	_ = binary.Write(buf, binary.LittleEndian, uint32(rate)) // byte rate
	_ = binary.Write(buf, binary.LittleEndian, uint16(1))    // block align
	_ = binary.Write(buf, binary.LittleEndian, uint16(8))    // bits
	buf.WriteString("data")
	_ = binary.Write(buf, binary.LittleEndian, uint32(n))
	buf.Write(make([]byte, n)) // silencio
	return buf.Bytes()
}
