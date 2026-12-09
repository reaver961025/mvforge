package cefvendor

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/reaver961025/mvforge/pkg/taurinrt"
)

// fixtureChunks parte el fixture de testdata en trozos .partNN y arma el
// packages/ vendorizado (con SHA256SUMS) en un third_party temporal.
func fixtureChunks(t *testing.T, breakSum bool) string {
	t.Helper()
	dir := t.TempDir()
	pkg := filepath.Join(dir, "cef", "packages")
	os.MkdirAll(pkg, 0o755)
	raw, err := os.ReadFile(filepath.Join("testdata", "fixture_linux64.tar.bz2"))
	if err != nil {
		t.Fatal(err)
	}
	// dos trozos, como los reales (≤90MB en producción)
	half := len(raw) / 2
	base := "cef_binary_9.9.9+gtest+chromium-99.0.9999.0_linux64_minimal.tar.bz2"
	os.WriteFile(filepath.Join(pkg, base+".part00"), raw[:half], 0o644)
	os.WriteFile(filepath.Join(pkg, base+".part01"), raw[half:], 0o644)
	sum := sha256.Sum256(raw)
	hexsum := hex.EncodeToString(sum[:])
	if breakSum {
		hexsum = strings.Repeat("0", 64)
	}
	os.WriteFile(filepath.Join(pkg, "SHA256SUMS"), []byte(hexsum+"  "+base+"\n"), 0o644)
	// caché aislada del usuario real
	t.Setenv("XDG_CACHE_HOME", filepath.Join(dir, "cache"))
	t.Setenv("MVFORGE_THIRD_PARTY", dir)
	return dir
}

func extractDist(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	// mini distribución con layout oficial Release/ + Resources/
	for rel, data := range map[string]string{
		"Release/libcef.so":       "c",
		"Release/icudtl.dat":      "i",
		"Resources/cef.pak":       "p",
		"Resources/locales/x.pak": "l",
	} {
		p := filepath.Join(dir, "cef", "linux64", rel)
		os.MkdirAll(filepath.Dir(p), 0o755)
		os.WriteFile(p, []byte(data), 0o644)
	}
	t.Setenv("MVFORGE_THIRD_PARTY", dir)
	return dir
}

func TestEnsureExtractsVendorChunks(t *testing.T) {
	fixtureChunks(t, false)
	c, err := FindChunks("linux")
	if err != nil {
		t.Fatalf("FindChunks: %v", err)
	}
	if c.Version != "9.9.9+gtest+chromium-99.0.9999.0" {
		t.Errorf("Version = %q", c.Version)
	}
	if len(c.Parts) != 2 {
		t.Errorf("Parts = %d", len(c.Parts))
	}
	dir, err := Ensure("linux", nil)
	if err != nil {
		t.Fatalf("Ensure: %v", err)
	}
	// la extracción conserva el layout oficial y valida contra taurinrt
	if err := taurinrt.ValidateCefBundle(dir, "linux"); err != nil {
		t.Errorf("ValidateCefBundle: %v", err)
	}
	for _, f := range []string{"Release/libcef.so", "Resources/cef.pak", "Resources/locales/en-US.pak", markerName} {
		if _, err := os.Stat(filepath.Join(dir, f)); err != nil {
			t.Errorf("falta %s tras la extracción", f)
		}
	}
	if got := markerVersion(dir); got != c.Version+"\n"+c.sum() {
		t.Errorf("marker = %q, want %q", got, c.Version+"\n"+c.sum())
	}
	// segunda Ensure reutiliza el caché (mismo dir, sin reextraer)
	dir2, err := Ensure("linux", nil)
	if err != nil || dir2 != dir {
		t.Errorf("Ensure repetida: dir=%q err=%v", dir2, err)
	}
}

func TestEnsureDetectsCorruptChunks(t *testing.T) {
	fixtureChunks(t, true)
	_, err := Ensure("linux", nil)
	if err == nil || !strings.Contains(err.Error(), "sha256") {
		t.Fatalf("Ensure con SHA256SUMS falso: err = %v", err)
	}
	// no deja restos: ni el parcial ni el destino quedan validables
	if d, ok := Find("linux"); ok {
		t.Errorf("quedó un directorio extraído tras el fallo: %s", d)
	}
}

func TestEnsureMissingChunksListsRoots(t *testing.T) {
	t.Setenv("MVFORGE_THIRD_PARTY", t.TempDir())
	t.Setenv("XDG_CACHE_HOME", filepath.Join(t.TempDir(), "cache"))
	_, err := Ensure("windows", nil)
	if err == nil {
		t.Fatal("Ensure sin paquetes debería fallar")
	}
	if !strings.Contains(err.Error(), "cef_binary_") || !strings.Contains(err.Error(), "packages") {
		t.Errorf("error sin hint del layout vendorizado: %v", err)
	}
}

func TestFindPreExtractedDist(t *testing.T) {
	dir := extractDist(t)
	got, ok := Find("linux")
	if !ok {
		t.Fatalf("Find no vio la distribución pre-extraída en %s", dir)
	}
	if got != filepath.Join(dir, "cef", "linux64") {
		t.Errorf("Find = %q", got)
	}
	d, err := Ensure("linux", nil)
	if err != nil || d != got {
		t.Errorf("Ensure = %q, %v", d, err)
	}
}

func TestValidateDistRejectsNonDist(t *testing.T) {
	flat := t.TempDir()
	os.WriteFile(filepath.Join(flat, "libcef.so"), []byte("x"), 0o644)
	os.WriteFile(filepath.Join(flat, "icudtl.dat"), []byte("x"), 0o644)
	os.WriteFile(filepath.Join(flat, "cef.pak"), []byte("x"), 0o644)
	if err := ValidateDist(flat, "linux"); err == nil {
		t.Error("ValidateDist aceptó un bundle plano (debe fallar; el plano lo valida taurinrt)")
	}
	// en cambio ValidateCefBundle acepta ambos layouts
	if err := taurinrt.ValidateCefBundle(flat, "linux"); err != nil {
		t.Errorf("ValidateCefBundle plano: %v", err)
	}
	dist := t.TempDir()
	os.MkdirAll(filepath.Join(dist, "Release"), 0o755)
	os.MkdirAll(filepath.Join(dist, "Resources"), 0o755)
	os.WriteFile(filepath.Join(dist, "Release", "libcef.so"), []byte("x"), 0o644)
	os.WriteFile(filepath.Join(dist, "Resources", "icudtl.dat"), []byte("x"), 0o644)
	os.WriteFile(filepath.Join(dist, "Resources", "cef.pak"), []byte("x"), 0o644)
	if err := taurinrt.ValidateCefBundle(dist, "linux"); err != nil {
		t.Errorf("ValidateCefBundle dist: %v", err)
	}
	if dirs := taurinrt.CefSourceDirs(dist); len(dirs) != 2 {
		t.Errorf("CefSourceDirs dist = %v", dirs)
	}
	if dirs := taurinrt.CefSourceDirs(flat); len(dirs) != 1 || dirs[0] != flat {
		t.Errorf("CefSourceDirs plano = %v", dirs)
	}
}

func TestPackageBaseNames(t *testing.T) {
	if DirName("windows") != "windows64" || DirName("linux") != "linux64" {
		t.Error("DirName")
	}
	if !strings.Contains(PackageBase("windows"), "windows64") ||
		!strings.HasSuffix(PackageBase("linux"), "linux64_minimal.tar.bz2") {
		t.Error("PackageBase")
	}
	if !strings.Contains(ChromiumVersion, ".") || !strings.Contains(Version, "chromium-") {
		t.Error("constantes de versión")
	}
}

// TestEnsureReextractsOnRegeneratedTarball: mismo nombre de paquete pero
// contenido regenerado (p.ej. make_cef_packages.sh re-optimizado) → el
// caché viejo no se reutiliza: Ensure re-extrae. Es el caso de usuarios
// con el caché del tarball sin strip (1.4 GB extraídos).
func TestEnsureReextractsOnRegeneratedTarball(t *testing.T) {
	dir := fixtureChunks(t, false)
	d1, err := Ensure("linux", nil)
	if err != nil {
		t.Fatalf("primera Ensure: %v", err)
	}
	// regenerar el tarball: mismo base, contenido diferente (otro paquete
	// .pak dentro → sha256 distinto en SHA256SUMS)
	pkg := filepath.Join(dir, "cef", "packages")
	base := "cef_binary_9.9.9+gtest+chromium-99.0.9999.0_linux64_minimal.tar.bz2"
	raw2 := append([]byte("otro-contenido-distinto"), 0, 1, 2, 3)
	half := len(raw2) / 2
	os.WriteFile(filepath.Join(pkg, base+".part00"), raw2[:half], 0o644)
	os.WriteFile(filepath.Join(pkg, base+".part01"), raw2[half:], 0o644)
	sum := sha256.Sum256(raw2)
	os.WriteFile(filepath.Join(pkg, "SHA256SUMS"),
		[]byte(hex.EncodeToString(sum[:])+"  "+base+"\n"), 0o644)
	// el marker del caché viejo ya no corresponde al sha nuevo
	c, err := FindChunks("linux")
	if err != nil {
		t.Fatal(err)
	}
	if markerVersion(d1) == c.sum() {
		t.Fatalf("el marker viejo (%q) no debía coincidir con el sha nuevo (%q)", markerVersion(d1), c.sum())
	}
	// Ensure detecta el desajuste y re-extrae (el fixture nuevo no es un
	// tarball CEF válido, así que esperamos el error de validación — la
	// señal clave es que NO devuelve el caché viejo sin más)
	_, err = Ensure("linux", nil)
	if err == nil {
		t.Fatal("Ensure debía fallar al re-extraer el fixture corrupto (no debía devolver el caché viejo)")
	}
}
