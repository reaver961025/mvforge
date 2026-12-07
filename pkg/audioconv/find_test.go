package audioconv_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/reaver961025/mvforge/pkg/audioconv"
)

func TestFindForVendoredBinaries(t *testing.T) {
	thirdParty, err := filepath.Abs("../../third_party")
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("MVFORGE_THIRD_PARTY", thirdParty)

	// linux: opusenc ELF estático
	enc, err := audioconv.FindFor("linux")
	if err != nil {
		t.Fatalf("linux: %v", err)
	}
	if enc.Kind != "opusenc" || strings.HasSuffix(enc.Path, ".exe") {
		t.Errorf("linux = %+v", enc)
	}

	// windows: el opusenc.exe oficial (PE32) vendido junto al ELF
	enc, err = audioconv.FindFor("windows")
	if err != nil {
		t.Fatalf("windows: %v", err)
	}
	if enc.Kind != "opusenc" || !strings.HasSuffix(enc.Path, "opusenc.exe") {
		t.Errorf("windows = %+v", enc)
	}
	if fi, err := os.Stat(enc.Path); err != nil || fi.Size() < 100000 {
		t.Errorf("opusenc.exe sospechoso: err=%v", err)
	}
}
