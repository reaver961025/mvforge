package pipeline_test

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/reaver961025/mvforge/internal/fixture"
	"github.com/reaver961025/mvforge/pkg/config"
	"github.com/reaver961025/mvforge/pkg/doctor"
	"github.com/reaver961025/mvforge/pkg/pipeline"
)

// aceStyleCore reemplaza los archivos del núcleo del fixture por código
// estilo RPG-MV-Ace: ES5 con herencia por prototipo, banner del repo,
// Utils.RPGMAKER_ENGINE = "Pixi v7", $dataXxx/$gameXxx y el mismo patrón de
// loader del motor original (encodeURIComponent + '.png').
func aceStyleCore(t *testing.T, root string) {
	t.Helper()
	core := `/**
 * RPG Maker MV Ace — CoreScript comunitario
 * @url https://github.com/RyanBram/RPG-MV-Ace
 */
function Game_Temp() {
    this.initialize.apply(this, arguments);
}
Game_Temp.prototype.initialize = function() {
    this._temp = null;
};
Utils.RPGMAKER_ENGINE = "Pixi v7";
Decrypter._ignoreList = [ "img/system/Window.png" ];
$gameTemp = new Game_Temp();
`
	if err := os.WriteFile(filepath.Join(root, "js", "rpg_core.js"), []byte(core), 0o644); err != nil {
		t.Fatal(err)
	}
	managers := `/**
 * RPG Maker MV Ace — Managers (ES5 para compatibilidad de plugins)
 */
ImageManager.loadBitmap = function(folder, filename, hue, smooth) {
    if (filename) {
        var path = 'img/' + folder + encodeURIComponent(filename) + '.png';
        var bitmap = this.loadNormalBitmap(path, hue || 0);
        return bitmap;
    }
};
DataManager.isDatabaseLoaded = function() {
    this._databaseFiles = ['Actors.json', 'System.json'];
    return $dataSystem !== undefined;
};
`
	if err := os.WriteFile(filepath.Join(root, "js", "rpg_managers.js"), []byte(managers), 0o644); err != nil {
		t.Fatal(err)
	}
	// plugin de la familia RPG Mixer de Ace con un literal de audio ogg
	mixerDir := filepath.Join(root, "js", "plugins", "rpg_mixer")
	if err := os.MkdirAll(mixerDir, 0o755); err != nil {
		t.Fatal(err)
	}
	mixer := `/* RPG Mixer — BackendManager (SpessaSynth/libopenmpt shims) */
RPGMixer.BackendManager = function() {
    this._bgmPath = "audio/bgm/Theme1.ogg";
};
`
	if err := os.WriteFile(filepath.Join(mixerDir, "BackendManager.js"), []byte(mixer), 0o644); err != nil {
		t.Fatal(err)
	}
}

// TestPipelineAceCoreScriptCompat (propuesta F): el pipeline completo
// (conversión AVIF, reescritura de referencias, poda, errorlog, empaquetado
// web) se comporta igual cuando el proyecto usa el CoreScript comunitario
// RPG-MV-Ace en lugar del oficial, y doctor identifica la distribución.
func TestPipelineAceCoreScriptCompat(t *testing.T) {
	if testing.Short() {
		t.Skip("short mode")
	}
	m := fixture.New(t.TempDir())
	out := t.TempDir()
	aceStyleCore(t, m.Root)

	// doctor debe reconocer el núcleo de Ace antes del build
	rep, err := doctor.Run(m.Root, doctor.Options{Platform: "linux"})
	if err != nil {
		t.Fatalf("doctor: %v", err)
	}
	if rep.Engine.Kind != "RPG-MV-Ace" {
		t.Fatalf("doctor no identificó RPG-MV-Ace, got %q", rep.Engine.Kind)
	}
	if !rep.Engine.MixerPlugin {
		t.Errorf("doctor debía detectar el plugin rpg_mixer")
	}

	cfg := config.Default()
	// AVIF con el binario vendido del repo (como TestPipelineMiniProject)
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, "third_party", "avifenc", "linux-amd64", "avifenc")); err == nil {
		t.Setenv("MVFORGE_THIRD_PARTY", filepath.Join(root, "third_party"))
	} else {
		t.Skip("sin avifenc vendido para linux-amd64")
	}
	cfg.Audio.Enabled = false

	res, err := pipeline.Run(context.Background(), pipeline.Options{
		ProjectPath: m.Root,
		Cfg:         cfg,
		Platform:    "linux",
		Formats:     []string{"web"},
		OutputDir:   out,
	})
	if err != nil {
		t.Fatalf("pipeline: %v", err)
	}

	// 1) el parche del loader del motor se aplicó al código ES5 de Ace
	foundLoader := false
	for _, p := range res.Rewrite.EnginePatches {
		if strings.Contains(p, "rpg_managers.js") {
			foundLoader = true
		}
	}
	if !foundLoader || len(res.Rewrite.EnginePatches) == 0 {
		t.Errorf("el loader de Ace no se parcheó: %v", res.Rewrite.EnginePatches)
	}

	// 2) los literales de imagen se reescribieron en el código de Ace
	if res.Rewrite.Replacements == 0 {
		t.Errorf("se esperaban reemplazos de literales (Decrypter/_ignoreList) en el núcleo de Ace")
	}
	stagingCore, err := os.ReadFile(filepath.Join(res.StagingDir, "js", "rpg_core.js"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(stagingCore), "img/system/Window.avif") {
		t.Errorf("Decrypter._ignoreList debía apuntar a Window.avif en staging")
	}

	// 3) el código ES5 de Ace queda intacto salvo los reemplazos exactos
	if !strings.Contains(string(stagingCore), "Game_Temp.prototype.initialize") {
		t.Errorf("la herencia por prototipo de Ace no debe modificarse")
	}

	// 4) el mixero plugin viaja sin cambios (su .ogg no se toca: audio off)
	stagingMixer, err := os.ReadFile(filepath.Join(res.StagingDir, "js", "plugins", "rpg_mixer", "BackendManager.js"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(stagingMixer), "audio/bgm/Theme1.ogg") {
		t.Errorf("el literal .ogg de RPG Mixer debe permanecer intacto")
	}

	// 5) el artefacto web se genera igual
	if len(res.Artifacts) != 1 || res.Artifacts[0].Kind != "web" {
		t.Errorf("se esperaba el artefacto web, got %+v", res.Artifacts)
	}
}
