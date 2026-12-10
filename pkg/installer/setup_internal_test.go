package installer

import (
	"strings"
	"testing"
)

// TestRenderWindowsSetupCefArgs verifica que setup.cmd del SFX define
// DSTURL (DST con barras /) y crea los accesos directos con los flags cef
// y la URL absoluta del directorio instalado. cefsimple sin --url abre su
// página por defecto, no el juego. Para wry (sin LaunchArgs) no debe
// aparecer nada de esto.
func TestRenderWindowsSetupCefArgs(t *testing.T) {
	cef := Meta{
		Name: "Mini_Quest", Title: "Mini Quest", Version: "1.0.0",
		ExeName: "taurin-cef.exe", Description: "juego",
		LaunchArgs: `--no-sandbox --allow-universal-access-from-files --url="file:///%GAMEDIR:\=/%www/index.html"`,
	}
	s := renderWindowsSetup(cef)
	for _, want := range []string{
		`set "DSTURL=%DST:\=/%"`,
		`$lnk.Arguments = '--no-sandbox --allow-universal-access-from-files --url="file:///%DSTURL%/www/index.html"';`,
	} {
		if !strings.Contains(s, want) {
			t.Errorf("setup.cmd cef sin %q:\n%s", want, s)
		}
	}
	if strings.Contains(s, "file://www/") {
		t.Errorf("setup.cmd cef con la URL rota file://www/:\n%s", s)
	}
	// ambos accesos directos (escritorio y menú inicio) llevan Arguments
	if got := strings.Count(s, "$lnk.Arguments"); got != 2 {
		t.Errorf("setup.cmd con %d accesos directos con Arguments, querían 2", got)
	}

	wry := Meta{Name: "Mini_Quest", Title: "Mini Quest", Version: "1.0.0",
		ExeName: "taurin.exe", Description: "juego"}
	s2 := renderWindowsSetup(wry)
	if strings.Contains(s2, "Arguments") || strings.Contains(s2, "DSTURL") {
		t.Errorf("setup.cmd wry no debe llevar Arguments/DSTURL:\n%s", s2)
	}
}
