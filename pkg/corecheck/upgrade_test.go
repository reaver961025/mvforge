package corecheck_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/reaver961025/mvforge/internal/fixture"
	"github.com/reaver961025/mvforge/pkg/corecheck"
)

// realisticIndex writes a stock MV-style index.html with an engine script
// list (rpg_core → plugins.js), like a real project's page.
func realisticIndex(root string, scripts ...string) error {
	var b strings.Builder
	b.WriteString("<!DOCTYPE html>\n<html><head><meta charset='utf-8'><title>T</title></head>\n<body>\n")
	for _, s := range scripts {
		b.WriteString("    <script type=\"text/javascript\" src=\"" + s + "\"></script>\n")
	}
	b.WriteString("</body></html>\n")
	return os.WriteFile(filepath.Join(root, "index.html"), []byte(b.String()), 0o644)
}

func TestUpgradeTransplantsCore(t *testing.T) {
	// proyecto objetivo: core stock (pixi 4.5.6 + pilib.js)
	target := fixture.New(t.TempDir()).Root
	writeCoreStub(t, target, "1.6.2", "version: '4.5.6',", []string{"rpg_managers.js", "rpg_objects.js", "rpg_scenes.js", "rpg_sprites.js", "rpg_windows.js"})
	if err := os.WriteFile(filepath.Join(target, "js", "libs", "pilib.js"), []byte("// viejo\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := realisticIndex(target,
		"js/libs/pilib.js", "js/libs/pixi.js",
		"js/rpg_core.js", "js/rpg_managers.js", "js/rpg_objects.js",
		"js/rpg_scenes.js", "js/rpg_sprites.js", "js/rpg_windows.js",
		"js/plugins.js", "js/main.js"); err != nil {
		t.Fatal(err)
	}
	origIndex, _ := os.ReadFile(filepath.Join(target, "index.html"))
	origCore, _ := os.ReadFile(filepath.Join(target, "js", "rpg_core.js"))

	// fuente actualizada: core MV-Ace style con pixi 8 y un módulo nuevo
	source := filepath.Join(t.TempDir(), "ace")
	if err := os.MkdirAll(filepath.Join(source, "js", "libs"), 0o755); err != nil {
		t.Fatal(err)
	}
	writeCoreStub(t, source, "1.6.2.1", "PIXI.VERSION = '8.0.4';",
		[]string{"rpg_managers.js", "rpg_objects.js", "rpg_scenes.js", "rpg_sprites.js", "rpg_windows.js", "rpg_mixer.js", "rpg_locale.js"})
	if err := os.WriteFile(filepath.Join(source, "js", "libs", "pixi.js"), []byte("// pixi 8 bundle (mvforge test)\nPIXI.VERSION = '8.0.4';\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := realisticIndex(source,
		"js/libs/pixi.js",
		"js/rpg_core.js", "js/rpg_managers.js", "js/rpg_objects_placeholder_should_not_exist.js",
		"js/rpg_scenes.js", "js/rpg_sprites.js", "js/rpg_windows.js",
		"js/rpg_mixer.js", "js/rpg_locale.js",
		"js/plugins.js", "js/main.js"); err != nil {
		t.Fatal(err)
	}
	// la fuente referencia un archivo que no existe → el upgrade debe fallar
	if _, err := corecheck.Upgrade(corecheck.UpgradeOptions{Source: source, Target: target}); err == nil {
		t.Fatalf("upgrade con fuente incompleta debía fallar")
	}
	// y no debe haber tocado el target (ni index.html ni el core)
	idx, _ := os.ReadFile(filepath.Join(target, "index.html"))
	if string(idx) != string(origIndex) {
		t.Errorf("el target cambió aunque el upgrade falló (index.html)")
	}
	coreAfter, _ := os.ReadFile(filepath.Join(target, "js", "rpg_core.js"))
	if string(coreAfter) != string(origCore) {
		t.Errorf("el target cambió aunque el upgrade falló (rpg_core.js)")
	}

	// fuente completa: quita el placeholder inexistente de la lista
	if err := realisticIndex(source,
		"js/libs/pixi.js",
		"js/rpg_core.js", "js/rpg_managers.js", "js/rpg_objects.js",
		"js/rpg_scenes.js", "js/rpg_sprites.js", "js/rpg_windows.js",
		"js/rpg_mixer.js", "js/rpg_locale.js",
		"js/plugins.js", "js/main.js"); err != nil {
		t.Fatal(err)
	}
	rep, err := corecheck.Upgrade(corecheck.UpgradeOptions{Source: source, Target: target})
	if err != nil {
		t.Fatal(err)
	}
	if rep.PixiFrom != "4.5.6" || rep.PixiTo != "8.0.4" || rep.CoreFrom != "1.6.2" || rep.CoreTo != "1.6.2.1" {
		t.Errorf("versiones = %+v", rep)
	}
	if rep.Files != 9 {
		t.Errorf("Files = %d (%v)", rep.Files, rep.Added)
	}
	// pilib.js fuera; rpg_mixer/rpg_locale dentro
	if !containsExact(rep.Removed, "js/libs/pilib.js") || !containsExact(rep.Added, "js/rpg_mixer.js") || !containsExact(rep.Added, "js/rpg_locale.js") {
		t.Errorf("added = %v removed = %v", rep.Added, rep.Removed)
	}

	idx, _ = os.ReadFile(filepath.Join(target, "index.html"))
	html := string(idx)
	for _, want := range []string{"js/rpg_mixer.js", "js/rpg_locale.js", "js/libs/pixi.js"} {
		if !strings.Contains(html, `src="`+want+`"`) {
			t.Errorf("index.html sin %s", want)
		}
	}
	if strings.Contains(html, "pilib.js") {
		t.Errorf("index.html aún referencia pilib.js")
	}
	if !strings.Contains(html, `src="js/plugins.js"`) || !strings.Contains(html, `src="js/main.js"`) {
		t.Errorf("index.html perdió plugins.js o main.js")
	}
	// orden: los scripts de motor quedan antes que plugins.js
	if strings.Index(html, "js/plugins.js") < strings.Index(html, "js/rpg_mixer.js") {
		t.Errorf("plugins.js ya no va al final del bloque de motor")
	}
	// los archivos nuevos existen en el target y el core viejo fue reemplazado
	for _, f := range []string{"js/rpg_mixer.js", "js/rpg_locale.js", "js/libs/pixi.js", "js/rpg_core.js"} {
		if _, err := os.Stat(filepath.Join(target, f)); err != nil {
			t.Errorf("falta %s en el target", f)
		}
	}
	core, _ := os.ReadFile(filepath.Join(target, "js", "rpg_core.js"))
	if string(core) == string(origCore) {
		t.Errorf("rpg_core.js del target no fue reemplazado")
	}
	if !strings.Contains(rep.Text, "4.5.6") || !strings.Contains(rep.Text, "8.0.4") {
		t.Errorf("text = %s", rep.Text)
	}

	// idempotencia: reaplicar no añade duplicados
	rep2, err := corecheck.Upgrade(corecheck.UpgradeOptions{Source: source, Target: target})
	if err != nil {
		t.Fatal(err)
	}
	if len(rep2.Added) != 0 || len(rep2.Removed) != 0 || rep2.Files != 9 {
		t.Errorf("reaplicación = %+v", rep2)
	}
	idx2, _ := os.ReadFile(filepath.Join(target, "index.html"))
	if strings.Count(string(idx2), "rpg_mixer.js") != 1 {
		t.Errorf("duplicados tras reaplicar")
	}
}

func TestUpgradeErrors(t *testing.T) {
	target := fixture.New(t.TempDir()).Root
	if _, err := corecheck.Upgrade(corecheck.UpgradeOptions{Source: target, Target: target}); err == nil {
		t.Errorf("source == target debía fallar")
	}
	if _, err := corecheck.Upgrade(corecheck.UpgradeOptions{Source: t.TempDir(), Target: target}); err == nil {
		t.Errorf("fuente sin core debía fallar")
	}
	src := t.TempDir()
	writeCoreStub(t, src, "1.6.2", "version: '4.5.6',", nil)
	if _, err := corecheck.Upgrade(corecheck.UpgradeOptions{Source: src, Target: t.TempDir()}); err == nil {
		t.Errorf("target sin index.html debía fallar")
	}
}

func containsExact(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}
