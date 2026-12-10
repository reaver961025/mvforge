package taurinrt

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// mkThirdParty creates a third_party tree with runtime binaries for the
// given engines and registers it via MVFORGE_THIRD_PARTY.
func mkThirdParty(t *testing.T, platform string, engines ...string) string {
	t.Helper()
	dir := t.TempDir()
	for _, e := range engines {
		bin := filepath.Join(dir, "taurin-bin", platform, ExeNameFor(platform, e))
		if err := os.MkdirAll(filepath.Dir(bin), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(bin, []byte("#!/bin/sh\n# mvforge test runtime\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("MVFORGE_THIRD_PARTY", dir)
	return dir
}

func mkCefBundle(t *testing.T, platform string) string {
	t.Helper()
	dir := t.TempDir()
	files := []string{"icudtl.dat", "cef.pak"}
	if platform == "windows" {
		files = append(files, "libcef.dll", "chrome_elf.dll")
	} else {
		files = append(files, "libcef.so")
	}
	for _, f := range files {
		if err := os.WriteFile(filepath.Join(dir, f), []byte("mvforge-test"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

// searchWithBinariesAbsent points MVFORGE_THIRD_PARTY at an empty tree so
// the vendored repo binaries are invisible; it returns the previous value.
func searchWithBinariesAbsent(t *testing.T) string {
	t.Helper()
	prev, had := os.LookupEnv("MVFORGE_THIRD_PARTY")
	t.Setenv("MVFORGE_THIRD_PARTY", t.TempDir())
	if !had {
		return ""
	}
	return prev
}

func TestFindEngineWryAndCef(t *testing.T) {
	// wry: compat con Find original
	mkThirdParty(t, "linux", EngineWry)
	rt, err := Find("linux")
	if err != nil || rt.Engine != EngineWry || filepath.Base(rt.ExePath()) != "taurin" {
		t.Errorf("Find wry = %v, %v", rt, err)
	}
	// cef sin binario → ErrNotFound (ambos flavors se vendorizan hoy: el
	// mensaje apunta a los releases del repo)
	saved := searchWithBinariesAbsent(t)
	_, err = FindEngine("linux", EngineCef)
	if err == nil || !strings.Contains(err.Error(), "taurin-bin") {
		t.Errorf("cef sin binario: err = %v", err)
	}
	t.Setenv("MVFORGE_THIRD_PARTY", saved)
	// cef con binario coexistiendo con wry
	mkThirdParty(t, "linux", EngineWry, EngineCef)
	rt, err = FindEngine("linux", EngineCef)
	if err != nil || rt.Engine != EngineCef || filepath.Base(rt.ExePath()) != "taurin-cef" {
		t.Errorf("FindEngine cef = %v, %v", rt, err)
	}
	// windows
	mkThirdParty(t, "windows", EngineCef)
	rt, err = FindEngine("windows", EngineCef)
	if err != nil || filepath.Base(rt.ExePath()) != "taurin-cef.exe" {
		t.Errorf("windows cef = %v, %v", rt, err)
	}
	// engine desconocido
	if _, err = FindEngine("linux", "electron"); err == nil {
		t.Error("engine desconocido debía fallar")
	}
	if ValidEngine("electron") || !ValidEngine("wry") || !ValidEngine("cef") {
		t.Error("ValidEngine")
	}
}

func TestValidateCefBundle(t *testing.T) {
	if err := ValidateCefBundle(mkCefBundle(t, "linux"), "linux"); err != nil {
		t.Errorf("bundle linux válido: %v", err)
	}
	if err := ValidateCefBundle(mkCefBundle(t, "windows"), "windows"); err != nil {
		t.Errorf("bundle windows válido: %v", err)
	}
	// faltantes: libcef y pak
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "icudtl.dat"), []byte("x"), 0o644)
	err := ValidateCefBundle(dir, "linux")
	if err == nil || !strings.Contains(err.Error(), "libcef.so") || !strings.Contains(err.Error(), "*.pak") {
		t.Errorf("validación incompleta: %v", err)
	}
}

func TestInstallCefCopiesBundle(t *testing.T) {
	mkThirdParty(t, "linux", EngineCef)
	rt, err := FindEngine("linux", EngineCef)
	if err != nil {
		t.Fatal(err)
	}
	bundle := mkCefBundle(t, "linux")
	if err := os.MkdirAll(filepath.Join(bundle, "locales"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(bundle, "locales", "en-US.pak"), []byte("pak"), 0o644); err != nil {
		t.Fatal(err)
	}
	rt.CefDir = bundle
	dst := t.TempDir()
	_, err = rt.Install(dst, "Mi Juego")
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{"Mi Juego", "libcef.so", "icudtl.dat", "cef.pak", "locales/en-US.pak"} {
		if _, err := os.Stat(filepath.Join(dst, f)); err != nil {
			t.Errorf("release sin %s", f)
		}
	}
}

// TestLaunchArgsURLAbsoluta reproduce el bug del reporte ERR_INVALID_URL:
// el launch anterior emitía --url=file://www/index.html — en una URL
// file:// lo que sigue a file:// es el HOST, no la ruta, y Chromium
// rechaza la URL. Los args deben construir file:///<ruta-absoluta> en
// runtime ($PWD en sh; %GAMEDIR% con barras / en el .bat) y jamás contener
// la forma rota file://www/.
func TestLaunchArgsURLAbsoluta(t *testing.T) {
	cefSh := Runtime{Platform: "linux", Engine: EngineCef}
	args := cefSh.LaunchArgs()
	joined := strings.Join(args, " ")
	for _, want := range []string{"--no-sandbox", "--allow-universal-access-from-files", `--url="file://$PWD/www/index.html"`} {
		if !strings.Contains(joined, want) {
			t.Errorf("cef/linux LaunchArgs sin %q: %q", want, joined)
		}
	}
	if strings.Contains(joined, "file://www/") {
		t.Errorf("cef/linux LaunchArgs con la URL rota file://www/: %q", joined)
	}

	// start.sh: URL absoluta en runtime + cd con || exit 1
	sh := cefSh.LauncherScript("taurin-cef")
	for _, want := range []string{`cd "$(dirname "$0")" || exit 1`, `exec ./taurin-cef --no-sandbox --allow-universal-access-from-files --url="file://$PWD/www/index.html" "$@"`} {
		if !strings.Contains(sh, want) {
			t.Errorf("start.sh cef sin %q:\n%s", want, sh)
		}
	}
	if strings.Contains(sh, "file://www/") {
		t.Errorf("start.sh cef con la URL rota file://www/:\n%s", sh)
	}

	// start.bat (windows): %~dp0 acaba en barra invertida; la URL requiere
	// barras / — GAMEDIR normalizada + set previo
	cefBat := Runtime{Platform: "windows", Engine: EngineCef}
	bat := cefBat.LauncherScript("taurin-cef.exe")
	for _, want := range []string{`set "GAMEDIR=%~dp0"`, `--url="file:///%GAMEDIR:\=/%www/index.html"`, `taurin-cef.exe`} {
		if !strings.Contains(bat, want) {
			t.Errorf("start.bat cef sin %q:\n%s", want, bat)
		}
	}
	if strings.Contains(bat, "file://www/") {
		t.Errorf("start.bat cef con la URL rota file://www/:\n%s", bat)
	}

	// wry: sin flags y sin cambios en los lanzadores
	wrySh := Runtime{Platform: "linux", Engine: EngineWry}
	if got := wrySh.LaunchArgs(); got != nil {
		t.Errorf("wry con flags: %q", got)
	}
	if strings.Contains(wrySh.LauncherScript("taurin"), "--url") {
		t.Error("wry: start.sh no debe llevar --url")
	}
	wryBat := Runtime{Platform: "windows", Engine: EngineWry}
	if strings.Contains(wryBat.LauncherScript("taurin.exe"), "GAMEDIR") {
		t.Error("wry: start.bat no debe definir GAMEDIR")
	}
}
