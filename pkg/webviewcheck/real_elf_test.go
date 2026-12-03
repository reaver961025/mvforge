package webviewcheck

import (
	"os"
	"strings"
	"testing"
)

// TestParseRealELF runs against a real shared library when
// MVFORGE_TEST_ELF points to one (e.g. the jammy libwebkit2gtk-4.1.so.0),
// validating the pure-Go parser on production binaries.
func TestParseRealELF(t *testing.T) {
	path := os.Getenv("MVFORGE_TEST_ELF")
	if path == "" {
		t.Skip("MVFORGE_TEST_ELF no definido")
	}
	needed, err := parseNeeded(path)
	if err != nil {
		t.Fatalf("parseNeeded(%s): %v", path, err)
	}
	if len(needed) < 5 {
		t.Fatalf("muy pocas NEEDED (%d): %v", len(needed), needed)
	}
	joined := strings.Join(needed, " ")
	t.Logf("NEEDED (%d): %s", len(needed), joined)
	for _, want := range []string{"libc.so.6", "libglib"} {
		if !strings.Contains(joined, want) {
			t.Errorf("esperaba %q entre las NEEDED", want)
		}
	}
	avif := hasLibPrefix(needed, "libavif.so")
	t.Logf("AVIF nativo: %v", avif)
}
