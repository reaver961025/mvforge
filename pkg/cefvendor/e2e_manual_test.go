//go:build manual

// Test E2E manual sobre los paquetes vendorizados REALES de
// third_party/cef/packages (497 MB): reensambla y extrae en streaming al
// caché verificando el SHA-256. No corre en CI (los paquetes pesan);
// úsalo tras regenerar los paquetes con scripts/make_cef_packages.sh:
//
//	go test -tags manual ./pkg/cefvendor/
package cefvendor

import (
	"path/filepath"
	"testing"

	"github.com/reaver961025/mvforge/pkg/taurinrt"
)

func TestRealVendorPackages(t *testing.T) {
	if testing.Short() {
		t.Skip("short mode")
	}
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("MVFORGE_THIRD_PARTY", filepath.Join(root, "third_party"))
	if _, err := FindChunks("linux"); err != nil {
		t.Skipf("paquetes vendorizados no presentes: %v", err)
	}
	for _, plat := range []string{"linux", "windows"} {
		dir, err := Ensure(plat, func(m string) { t.Log(m) })
		if err != nil {
			t.Fatalf("Ensure(%s): %v", plat, err)
		}
		if err := taurinrt.ValidateCefBundle(dir, plat); err != nil {
			t.Fatalf("ValidateCefBundle(%s): %v", plat, err)
		}
		if err := ValidateDist(dir, plat); err != nil {
			t.Fatalf("ValidateDist(%s): %v", plat, err)
		}
		t.Logf("%s: distribución CEF %s lista en %s", plat, PackageVersion(plat), dir)
	}
}
