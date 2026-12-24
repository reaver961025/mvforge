package assetaudit_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/reaver961025/mvforge/internal/fixture"
	"github.com/reaver961025/mvforge/pkg/assetaudit"
)

func auditMini(t *testing.T, o assetaudit.Options) (*assetaudit.Report, string) {
	t.Helper()
	m := fixture.New(t.TempDir())
	rep, err := assetaudit.Audit(m.Root, o)
	if err != nil {
		t.Fatalf("Audit: %v", err)
	}
	return rep, m.Root
}

func TestUnusedAudioDetected(t *testing.T) {
	rep, _ := auditMini(t, assetaudit.Options{KeepSystemImg: true})
	// Theme1 (System.json + Map001) y Cursor (System.json) referenciados;
	// Unused.ogg no aparece en ningún lado.
	found := false
	for _, c := range rep.Candidates {
		if strings.HasSuffix(c, "audio/bgm/Unused.ogg") {
			found = true
		}
	}
	if !found {
		t.Fatalf("Unused.ogg no detectado; candidates=%v", rep.Candidates)
	}
	for _, c := range rep.Candidates {
		if strings.Contains(c, "Theme1") || strings.Contains(c, "Cursor") {
			t.Errorf("audio referenciado marcado como candidato: %s", c)
		}
	}
}

func TestReferencedImagesKept(t *testing.T) {
	rep, _ := auditMini(t, assetaudit.Options{KeepSystemImg: true})
	// Event2 (Map001 + plugins.js), Scene1 no referenciado → candidato
	for _, c := range rep.Candidates {
		if strings.Contains(c, "Event2") {
			t.Errorf("Event2 referenciado marcado como candidato: %s", c)
		}
	}
	hasScene1 := false
	for _, c := range rep.Candidates {
		if strings.Contains(c, "Scene1") {
			hasScene1 = true
		}
	}
	if !hasScene1 {
		t.Errorf("Scene1.png (no referenciado) debería ser candidato; got %v", rep.Candidates)
	}
}

func TestKeepSystemImgRule(t *testing.T) {
	rep, _ := auditMini(t, assetaudit.Options{KeepSystemImg: true})
	for _, c := range rep.Candidates {
		if strings.HasPrefix(c, "img/system/") {
			t.Errorf("img/system no se respeta: %s", c)
		}
	}
	// sin la regla, IconSet.png (no referenciado por nombre en data ni js) cae
	rep2, _ := auditMini(t, assetaudit.Options{KeepSystemImg: false})
	iconset := false
	for _, c := range rep2.Candidates {
		if strings.HasSuffix(c, "img/system/IconSet.png") {
			iconset = true
		}
	}
	if !iconset {
		t.Errorf("sin regla, IconSet.png debería ser candidato; got %v", rep2.Candidates)
	}
}

func TestKeepGlobs(t *testing.T) {
	rep, _ := auditMini(t, assetaudit.Options{KeepSystemImg: true, KeepGlobs: []string{"img/pictures/**"}})
	for _, c := range rep.Candidates {
		if strings.HasPrefix(c, "img/pictures/") {
			t.Errorf("KeepGlobs pictures no respetado: %s", c)
		}
	}
}

func TestPruneRemovesCandidates(t *testing.T) {
	rep, root := auditMini(t, assetaudit.Options{KeepSystemImg: true})
	n, err := assetaudit.Prune(root, rep)
	if err != nil {
		t.Fatal(err)
	}
	if n == 0 {
		t.Fatal("no se borró nada")
	}
	for _, c := range rep.Candidates {
		if _, err := os.Stat(filepath.Join(root, filepath.FromSlash(c))); !os.IsNotExist(err) {
			t.Errorf("sigue existiendo: %s", c)
		}
	}
	// el audio referenciado sigue
	for _, keep := range []string{"audio/bgm/Theme1.ogg", "audio/se/Cursor.ogg", "img/pictures/Event2.png"} {
		if _, err := os.Stat(filepath.Join(root, keep)); err != nil {
			t.Errorf("borrado indebido: %s (%v)", keep, err)
		}
	}
	// no quedan directorios vacíos nuevos en audio
	if _, err := os.Stat(filepath.Join(root, "audio", "se")); err == nil {
		// Cursor vive ahí: OK
	} else {
		t.Error("audio/se no debería desaparecer (Cursor.ogg vive ahí)")
	}
}

func TestCaseInsensitiveReference(t *testing.T) {
	m := fixture.New(t.TempDir())
	// referenciar Scene1 con mayúsculas distintas en un plugin
	p := filepath.Join(m.Root, "js", "plugins", "SomePlugin.js")
	os.WriteFile(p, []byte(`show("scene1");`), 0o644)
	rep, err := assetaudit.Audit(m.Root, assetaudit.Options{KeepSystemImg: true})
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range rep.Candidates {
		if strings.Contains(c, "Scene1") {
			t.Errorf("referencia case-insensitive no detectada: %s", c)
		}
	}
}

// Regresión: la alternación de RE2 es leftmost-first y un nombre corto
// ordenado antes que uno largo se tragaba la ocurrencia del largo
// ("battle" comiéndose "battle1") y el asset largo se podaba pese a estar
// referenciado (Battle1 en System.json de un proyecto real). Lo largo debe
// ganar en cada posición; la recursión corta sigue siendo candidata.
func TestShortNameMustNotSwallowLongerReference(t *testing.T) {
	m := fixture.New(t.TempDir())
	for _, name := range []string{"battle", "battle1"} {
		p := filepath.Join(m.Root, "audio", "bgm", name+".ogg")
		if err := os.WriteFile(p, []byte("ogg"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	// solo battle1 está referenciado (battle nunca aparece en el corpus)
	p := filepath.Join(m.Root, "js", "plugins", "SomePlugin.js")
	if err := os.WriteFile(p, []byte(`AudioManager.playBgm({name:"Battle1"});`), 0o644); err != nil {
		t.Fatal(err)
	}
	rep, err := assetaudit.Audit(m.Root, assetaudit.Options{KeepSystemImg: true})
	if err != nil {
		t.Fatal(err)
	}
	// battle1 debe conservarse; battle puede salir como candidato, pero el
	// modelo de seguridad substring-based también lo da por usado si su
	// nombre aparece dentro de otro ("battle" ⊂ "battle1"): ambos casos son
	// válidos, lo que NO puede pasar es podar battle1.
	for _, c := range rep.Candidates {
		if strings.HasSuffix(c, "audio/bgm/battle1.ogg") {
			t.Error("battle1.ogg podado pese a estar referenciado (swallow de alternación)")
		}
	}
}

// v0.14.4: un plugin pasa un literal de carpeta al cargador y compone el
// nombre del archivo en runtime (patrón de YEP_CoreEngine.js en el menú de
// Claire's Quest). La carpeta custom se conserva entera y queda declarada
// en el informe.
func TestDynamicFolderKeptWhole(t *testing.T) {
	m := fixture.New(t.TempDir())
	portraits := filepath.Join(m.Root, "img", "ui", "Portraits")
	if err := os.MkdirAll(portraits, 0o755); err != nil {
		t.Fatal(err)
	}
	names := []string{"Defiance_Default", "Neutral_Maid", "Seduction_Nun"}
	for _, n := range names {
		if err := os.WriteFile(filepath.Join(portraits, n+".png"), []byte("png"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	code := `var bitmap = ImageManager.loadBitmap("img/ui/Portraits/", mood + '_' + outfit, 0, 0);`
	if err := os.WriteFile(filepath.Join(m.Root, "js", "plugins", "MenuPortraits.js"), []byte(code), 0o644); err != nil {
		t.Fatal(err)
	}
	rep, err := assetaudit.Audit(m.Root, assetaudit.Options{KeepSystemImg: true})
	if err != nil {
		t.Fatal(err)
	}
	for _, n := range names {
		kept := true
		for _, c := range rep.Candidates {
			if strings.HasSuffix(c, "img/ui/Portraits/"+n+".png") {
				kept = false
			}
		}
		if !kept {
			t.Errorf("%s.png podado pese a vivir en una carpeta de carga dinámica", n)
		}
	}
	if rep.DynamicKept != len(names) {
		t.Errorf("DynamicKept = %d, quería %d", rep.DynamicKept, len(names))
	}
	found := false
	for _, f := range rep.DynamicFolders {
		if f == "img/ui/Portraits" {
			found = true
		}
	}
	if !found {
		t.Errorf("DynamicFolders = %v, sin img/ui/Portraits", rep.DynamicFolders)
	}
}

// Las carpetas estándar del motor NO se conservan enteras: sus nombres viven
// en data/*.json y conservarlas resucitaría el RTP por defecto. El prefijo
// dinámico de nombres ('pfx_' + i) sigue cubriendo los nombres compuestos.
func TestEngineStandardFoldersNotKeptWhole(t *testing.T) {
	m := fixture.New(t.TempDir())
	code := `ImageManager.loadPicture('img/pictures/', 'pfx_' + i, 0, true);`
	if err := os.WriteFile(filepath.Join(m.Root, "js", "plugins", "P.js"), []byte(code), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(m.Root, "img", "pictures", "Lone.png"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	rep, err := assetaudit.Audit(m.Root, assetaudit.Options{KeepSystemImg: true})
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range rep.DynamicFolders {
		if f == "img/pictures" {
			t.Errorf("img/pictures detectada como carpeta dinámica; DynamicFolders = %v", rep.DynamicFolders)
		}
	}
	lone := false
	for _, c := range rep.Candidates {
		if strings.HasSuffix(c, "img/pictures/Lone.png") {
			lone = true
		}
	}
	if !lone {
		t.Errorf("Lone.png conservada: la carpeta estándar se mantuvo entera; candidates=%v", rep.Candidates)
	}
}

// Un literal de carpeta con barras invertidas de Windows (como el que usaba
// YEP_CoreEngine.js en checkFileExistence) también declara la carpeta como
// de carga dinámica.
func TestWindowsStyleFolderConcatDetected(t *testing.T) {
	m := fixture.New(t.TempDir())
	dir := filepath.Join(m.Root, "img", "ui", "SL")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "Slot1.png"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	// en el archivo real los bytes son img\\ui\\SL\\ (escapes de JS)
	code := `var filePath = path.join(base, 'img\\ui\\SL\\' + slot + '.png');`
	if err := os.WriteFile(filepath.Join(m.Root, "js", "plugins", "SaveLoad.js"), []byte(code), 0o644); err != nil {
		t.Fatal(err)
	}
	rep, err := assetaudit.Audit(m.Root, assetaudit.Options{KeepSystemImg: true})
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, f := range rep.DynamicFolders {
		if f == "img/ui/SL" {
			found = true
		}
	}
	if !found {
		t.Errorf("DynamicFolders = %v, sin img/ui/SL (patrón Windows no detectado)", rep.DynamicFolders)
	}
	for _, c := range rep.Candidates {
		if strings.HasSuffix(c, "img/ui/SL/Slot1.png") {
			t.Error("Slot1.png podado pese a la carpeta dinámica estilo Windows")
		}
	}
}

// v0.16: composiciones con secuencias de control RPG Maker. Un evento pasa
// "画像-ero_syu_\V[181].png" a un plugin (CBR_EroStatus) que resuelve la
// variable y llama a loadPicture("ero_syu_3"). El nombre final jamás aparece
// en el corpus: el prefijo literal antes del splice debe conservar las
// imágenes ero_syu_*.png.
func TestControlSequencePrefixKept(t *testing.T) {
	m := fixture.New(t.TempDir())
	// CommonEvents.json crudo: como en el juego real, la barra va escapada
	// en el JSON ("\\V[181]" en el archivo).
	ev := `{"":[
 {"code":0,"parameters":[{"name":"EV001","pages":[]}]},
 {"code":655,"indent":0,"parameters":["画像-ero_syu_\\V[181].png"]},
 {"code":655,"indent":0,"parameters":["画像-sikyu_\\V[61].png"]}
]}`
	if err := os.WriteFile(filepath.Join(m.Root, "data", "CommonEvents.json"), []byte(ev), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, n := range []string{"ero_syu_0.png", "ero_syu_1.png", "sikyu_0.png"} {
		if err := os.WriteFile(filepath.Join(m.Root, "img", "pictures", n), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	rep, err := assetaudit.Audit(m.Root, assetaudit.Options{KeepSystemImg: true})
	if err != nil {
		t.Fatal(err)
	}
	// el prefijo detectado
	pf := map[string]bool{}
	for _, p := range rep.ControlPrefixes {
		pf[p] = true
	}
	if !pf["ero_syu_"] || !pf["sikyu_"] {
		t.Errorf("ControlPrefixes = %v, faltan ero_syu_/sikyu_", rep.ControlPrefixes)
	}
	for _, c := range rep.Candidates {
		if strings.Contains(c, "ero_syu_") || strings.Contains(c, "sikyu_") {
			t.Errorf("imagen con secuencia \\V podada: %s", c)
		}
	}
}

// v0.16: la cabeza del splice menor a 3 caracteres se descarta (un prefijo
// de 1-2 chars conservaría de más).
func TestControlSequenceShortHeadDropped(t *testing.T) {
	corpus := `"img/CG_\\V[3].png" y también "\\V[9].png"`
	got := assetaudit.ControlPrefixesOf(corpus)
	for _, p := range got {
		if len(p) < 3 {
			t.Errorf("prefijo corto %q no descartado: %v", p, got)
		}
	}
	if len(got) != 1 || got[0] != "CG_" {
		t.Errorf("ControlPrefixes = %v, quiero [CG_]", got)
	}
}
