package pipeline_test

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/reaver961025/mvforge/internal/fixture"
	"github.com/reaver961025/mvforge/pkg/config"
	"github.com/reaver961025/mvforge/pkg/pipeline"
)

// ffmpegMake genera un segundo de tono real en dir/name con el codec dado.
func ffmpegMake(t *testing.T, dir, name string, codecArgs ...string) {
	t.Helper()
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("sin ffmpeg en el PATH")
	}
	args := []string{"-y", "-loglevel", "error", "-f", "lavfi", "-i", "sine=frequency=440:duration=0.4"}
	args = append(args, codecArgs...)
	args = append(args, name)
	cmd := exec.Command("ffmpeg", args...)
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("ffmpeg %s: %v: %s", name, err, out)
	}
}

// probeCodec devuelve el codec real del fichero (ffprobe).
func probeCodec(t *testing.T, path string) string {
	t.Helper()
	if _, err := exec.LookPath("ffprobe"); err != nil {
		t.Skip("sin ffprobe en el PATH")
	}
	out, err := exec.Command("ffprobe", "-v", "error", "-select_streams", "a:0",
		"-show_entries", "stream=codec_name", "-of", "default=nw=1:nk=1", path).Output()
	if err != nil {
		t.Fatalf("ffprobe %s: %v", path, err)
	}
	return strings.TrimSpace(string(out))
}

// realAudioFixture: fixture con audio REAL (los .ogg sintéticos del fixture
// básico no los decodifica ffmpeg) — Theme1/Cursor reales, un hermano .m4a
// (duplicado muerto clásico) y un Battle1.wav referenciado por plugin.
func realAudioFixture(t *testing.T) *fixture.Mini {
	t.Helper()
	m := fixture.New(t.TempDir())
	ffmpegMake(t, filepath.Join(m.Root, "audio", "bgm"), "Theme1.ogg", "-c:a", "libvorbis", "-q:a", "2")
	ffmpegMake(t, filepath.Join(m.Root, "audio", "se"), "Cursor.ogg", "-c:a", "libvorbis", "-q:a", "2")
	os.Remove(filepath.Join(m.Root, "audio", "bgm", "Unused.ogg")) // sin decodificar: fuera
	// duplicados de formato muerto con hermano .ogg (el caso del repo MV)
	ffmpegMake(t, filepath.Join(m.Root, "audio", "bgm"), "Theme1.m4a", "-c:a", "aac", "-b:a", "32k")
	ffmpegMake(t, filepath.Join(m.Root, "audio", "bgm"), "Theme1.mp3", "-c:a", "libmp3lame", "-b:a", "48k")
	// WAV referenciado por un plugin con literal + por nombre
	if err := os.WriteFile(filepath.Join(m.Root, "audio", "bgm", "Battle1.wav"), wavBytes(0.4), 0o644); err != nil {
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
	return m
}

// TestPipelineAudioFormatsOpus: format=opus transcodifica TODO el audio
// superviviente a OGG Opus, purga el duplicado .m4a/.mp3, rescata el WAV y
// el proyecto original queda intacto.
func TestPipelineAudioFormatsOpus(t *testing.T) {
	if testing.Short() {
		t.Skip("short mode")
	}
	setThirdParty(t)
	m := realAudioFixture(t)
	out := t.TempDir()

	cfg := config.Default()
	cfg.Avif.Enabled = false // sin avifenc: el foco es el audio
	cfg.Audio.Format = "opus"
	cfg.Audio.Bitrate = 16

	res, err := pipeline.Run(context.Background(), pipeline.Options{
		ProjectPath: m.Root,
		Cfg:         cfg,
		Platform:    "linux",
		Formats:     []string{"none"}, // sin empaquetado: prueba de etapas
		OutputDir:   out,
	})
	if err != nil {
		t.Fatalf("pipeline: %v", err)
	}

	if res.Audio == nil {
		t.Fatal("sin resumen de audio")
	}
	// purga de duplicados muertos: Theme1.m4a + Theme1.mp3
	if res.Audio.PurgedFiles != 2 {
		t.Errorf("PurgedFiles = %d; want 2 (Theme1.m4a y Theme1.mp3)", res.Audio.PurgedFiles)
	}
	// transcodificados: Theme1.ogg (re-encode vorbis→opus) + Cursor.ogg + Battle1.wav
	if res.Audio.Converted != 3 {
		t.Errorf("Converted = %d; want 3 (Theme1.ogg, Cursor.ogg, Battle1.wav): %v", res.Audio.Converted, res.Audio)
	}
	if res.Audio.Failed != 0 {
		t.Errorf("Failed = %d (con ffmpeg presente no debería fallar nada)", res.Audio.Failed)
	}
	if res.Audio.Format != "opus" || res.Audio.Bitrate != 16 {
		t.Errorf("Format/Bitrate mal informados: %+v", res.Audio)
	}

	// Theme1.ogg es ahora OGG Opus (re-encoded en sitio)
	if got := probeCodec(t, filepath.Join(res.StagingDir, "audio", "bgm", "Theme1.ogg")); got != "opus" {
		t.Errorf("Theme1.ogg codec = %q; want opus", got)
	}
	// el WAV rescatado existe como .ogg y el original ya no
	if _, err := os.Stat(filepath.Join(res.StagingDir, "audio", "bgm", "Battle1.ogg")); err != nil {
		t.Errorf("Battle1.ogg ausente en staging: %v", err)
	}
	if _, err := os.Stat(filepath.Join(res.StagingDir, "audio", "bgm", "Battle1.wav")); !os.IsNotExist(err) {
		t.Errorf("Battle1.wav debería haberse convertido (y eliminado): %v", err)
	}
	// duplicados muertos fuera
	for _, gone := range []string{"audio/bgm/Theme1.m4a", "audio/bgm/Theme1.mp3"} {
		if _, err := os.Stat(filepath.Join(res.StagingDir, filepath.FromSlash(gone))); !os.IsNotExist(err) {
			t.Errorf("%s debería estar purgado", gone)
		}
	}
	// plugin reescrito al .ogg final
	b, err := os.ReadFile(filepath.Join(res.StagingDir, "js", "plugins", "AudioExt.js"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), `"Battle1.ogg"`) || strings.Contains(string(b), `"Battle1.wav"`) {
		t.Errorf("el literal Battle1.wav debía reescribirse a .ogg:\n%s", b)
	}
	// el proyecto ORIGINAL queda intacto (vorbis no tocado, wav presente, m4a presente)
	if got := probeCodec(t, filepath.Join(m.Root, "audio", "bgm", "Theme1.ogg")); got != "vorbis" {
		t.Errorf("el proyecto original no debe mutar (codec %q)", got)
	}
	if _, err := os.Stat(filepath.Join(m.Root, "audio", "bgm", "Theme1.m4a")); err != nil {
		t.Errorf("el .m4a original debe seguir en el proyecto: %v", err)
	}
	if _, err := os.Stat(filepath.Join(m.Root, "audio", "bgm", "Battle1.wav")); err != nil {
		t.Errorf("el WAV original debe seguir en el proyecto: %v", err)
	}
	// nada de audio muerto en la auditoría: todo lo referenciado es .ogg
	if len(res.Prune.AudioDead) != 0 {
		t.Errorf("AudioDead debería estar vacío; got %v", res.Prune.AudioDead)
	}
}

// TestPipelineAudioFormatsMP3: format=mp3 cambia la extensión final y
// parchea AudioManager.audioFileExt para pedirla.
func TestPipelineAudioFormatsMP3(t *testing.T) {
	if testing.Short() {
		t.Skip("short mode")
	}
	setThirdParty(t)
	m := realAudioFixture(t)
	out := t.TempDir()

	// el motor decide .ogg/.m4a en runtime: el parche debe reescribirlo a .mp3
	managers := filepath.Join(m.Root, "js", "rpg_managers.js")
	b, err := os.ReadFile(managers)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(managers, append(b, []byte(`
AudioManager.audioFileExt = function() {
    if (Utils.canPlayOgg()) {
        return '.ogg';
    } else {
        return '.m4a';
    }
};
`)...), 0o644); err != nil {
		t.Fatal(err)
	}

	cfg := config.Default()
	cfg.Avif.Enabled = false
	cfg.Audio.Format = "mp3"
	cfg.Audio.Bitrate = 32

	res, err := pipeline.Run(context.Background(), pipeline.Options{
		ProjectPath: m.Root,
		Cfg:         cfg,
		Platform:    "linux",
		Formats:     []string{"none"}, // sin empaquetado: prueba de etapas
		OutputDir:   out,
	})
	if err != nil {
		t.Fatalf("pipeline: %v", err)
	}
	if res.Audio == nil || res.Audio.Converted != 3 {
		t.Fatalf("Converted = 3 esperado (2 ogg + 1 wav): %+v", res.Audio)
	}
	// ficheros finales en .mp3 y con codec mp3
	if got := probeCodec(t, filepath.Join(res.StagingDir, "audio", "bgm", "Theme1.mp3")); got != "mp3" {
		t.Errorf("Theme1.mp3 codec = %q", got)
	}
	if _, err := os.Stat(filepath.Join(res.StagingDir, "audio", "bgm", "Battle1.mp3")); err != nil {
		t.Errorf("Battle1.mp3 ausente: %v", err)
	}
	if _, err := os.Stat(filepath.Join(res.StagingDir, "audio", "bgm", "Theme1.ogg")); !os.IsNotExist(err) {
		t.Errorf("el .ogg original debería haberse sustituido por .mp3")
	}
	// audioFileExt parcheado a .mp3 en el staging
	pb, err := os.ReadFile(filepath.Join(res.StagingDir, "js", "rpg_managers.js"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(pb), "'.ogg'") || strings.Contains(string(pb), "'.m4a'") {
		t.Errorf("audioFileExt sin parchear:\n%s", pb)
	}
	// el plugin apunta a .mp3
	jb, err := os.ReadFile(filepath.Join(res.StagingDir, "js", "plugins", "AudioExt.js"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(jb), `"Battle1.mp3"`) {
		t.Errorf("el literal debía reescribirse a .mp3:\n%s", jb)
	}
}
