package pipeline_test

import (
	"archive/zip"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/reaver961025/mvforge/internal/fixture"
	"github.com/reaver961025/mvforge/pkg/config"
	"github.com/reaver961025/mvforge/pkg/pipeline"
)

// TestPipelineWebFormat: el formato web empaqueta el staging procesado como
// zip con index.html en la raíz, sin runtime ni launchers (inspirado en el
// reproductor HTML5 de RPG-MV-Ace; itch.io y hosts estáticos lo esperan así).
func TestPipelineWebFormat(t *testing.T) {
	if testing.Short() {
		t.Skip("short mode")
	}
	setThirdParty(t)
	m := fixture.New(t.TempDir())
	out := t.TempDir()

	cfg := config.Default()
	cfg.Avif.Enabled = false // sin avifenc en este test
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
	if len(res.Artifacts) != 1 || res.Artifacts[0].Kind != "web" {
		t.Fatalf("se esperaba un artefacto web, got %+v", res.Artifacts)
	}
	zipPath := res.Artifacts[0].Path
	if !strings.HasSuffix(zipPath, "-web.zip") {
		t.Errorf("nombre inesperado: %s", zipPath)
	}
	if st, err := os.Stat(zipPath); err != nil || st.Size() == 0 {
		t.Fatalf("zip ausente o vacío: %v %v", st, err)
	}

	zr, err := zip.OpenReader(zipPath)
	if err != nil {
		t.Fatalf("abrir zip: %v", err)
	}
	defer zr.Close()
	var haveIndex, haveMain, haveAudio bool
	for _, f := range zr.File {
		switch f.Name {
		case "index.html":
			haveIndex = true
		case "js/main.js":
			haveMain = true
		case "audio/bgm/Theme1.ogg":
			haveAudio = true
		}
		if f.Name == "taurin" || f.Name == "start.sh" {
			t.Errorf("el zip web no debe contener runtime/launchers: %s", f.Name)
		}
	}
	if !haveIndex || !haveMain || !haveAudio {
		t.Errorf("contenido incompleto: index=%v main=%v audio=%v", haveIndex, haveMain, haveAudio)
	}
}

// TestPipelineAudioStep: el paso audioconv convierte WAV→OGG Opus en el
// staging, deja intacto el proyecto original y reescribe los literales
// "Name.wav" → "Name.ogg" de plugins y datos.
func TestPipelineAudioStep(t *testing.T) {
	if testing.Short() {
		t.Skip("short mode")
	}
	if _, err := audioconvFind(); err != nil {
		t.Skip("sin codificador de audio disponible:", err)
	}
	setThirdParty(t)
	m := fixture.New(t.TempDir())
	out := t.TempDir()

	// WAV sin comprimir (sin .ogg previo con el mismo nombre) referenciado
	// por un plugin; el literal aparece en el corpus de la auditoría así que
	// la poda lo conserva tras la conversión.
	if err := os.WriteFile(filepath.Join(m.Root, "audio", "bgm", "Battle1.wav"),
		wavBytes(0.4), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(m.Root, "js", "plugins", "AudioExt.js"), []byte(`
AudioExt.pluginCommand = function() {
    var battle = "Battle1.wav";  // referencia literal que debe reescribirse
    AudioManager.playBgm({name: "Battle1", volume: 90, pitch: 100, pan: 0});
};
`), 0o644); err != nil {
		t.Fatal(err)
	}

	cfg := config.Default()
	cfg.Avif.Enabled = false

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
	if res.Audio == nil || res.Audio.Converted != 1 {
		t.Fatalf("se esperaba 1 WAV convertido, got %+v", res.Audio)
	}
	// en WAVs diminutos el CBR de Opus puede pesar más que el PCM; la
	// reducción real se valida en juegos con BGM de minutos (se informa
	// en el resumen), así que aquí solo se exige conversión válida
	if res.Audio.OpusBytes <= 0 || res.Audio.OrigBytes <= 0 {
		t.Errorf("bytes de conversión no válidos: %d → %d", res.Audio.OrigBytes, res.Audio.OpusBytes)
	}

	// el proyecto original conserva el WAV (el pipeline nunca lo modifica)
	if _, err := os.Stat(filepath.Join(m.Root, "audio", "bgm", "Battle1.wav")); err != nil {
		t.Errorf("el WAV del proyecto original no debe eliminarse: %v", err)
	}

	// el plugin reescrito vive en el staging
	pluginPath := filepath.Join(res.StagingDir, "js", "plugins", "AudioExt.js")
	b, err := os.ReadFile(pluginPath)
	if err != nil {
		t.Fatalf("plugin en staging: %v", err)
	}
	if !strings.Contains(string(b), `"Battle1.ogg"`) {
		t.Errorf("el literal Battle1.wav debía reescribirse a .ogg: %s", b)
	}
	// el reemplazo se contó
	if res.Rewrite == nil || res.Rewrite.Replacements == 0 {
		t.Errorf("Rewrite.Replacements debería contener el reemplazo de audio")
	}
}
