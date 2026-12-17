package audioconv_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/reaver961025/mvforge/pkg/audioconv"
)

func TestParseFormatAliases(t *testing.T) {
	cases := map[string]audioconv.Format{
		"opus":    audioconv.FormatOpus,
		"vorbis":  audioconv.FormatVorbis,
		"ogg":     audioconv.FormatVorbis,
		"mp3":     audioconv.FormatMP3,
		"aac":     audioconv.FormatAAC,
		"m4a":     audioconv.FormatAAC,
		"Opus":    audioconv.FormatOpus, // case-insensitive
		" vorbis": audioconv.FormatVorbis,
	}
	for in, want := range cases {
		got, ok := audioconv.ParseFormat(in)
		if !ok || got != want {
			t.Errorf("ParseFormat(%q) = %v,%v; want %v", in, got, ok, want)
		}
	}
	for _, bad := range []string{"", "keep", "wma", "flac"} {
		if _, ok := audioconv.ParseFormat(bad); ok {
			t.Errorf("ParseFormat(%q) debería fallar", bad)
		}
	}
}

func TestFormatExtAndBitrate(t *testing.T) {
	if got := audioconv.FormatOpus.Ext(); got != ".ogg" {
		t.Errorf("opus viaja en .ogg, got %s", got)
	}
	if got := audioconv.FormatVorbis.Ext(); got != ".ogg" {
		t.Errorf("vorbis viaja en .ogg, got %s", got)
	}
	if got := audioconv.FormatMP3.Ext(); got != ".mp3" {
		t.Errorf("mp3 Ext, got %s", got)
	}
	if got := audioconv.FormatAAC.Ext(); got != ".m4a" {
		t.Errorf("aac viaja en .m4a, got %s", got)
	}
	if got := audioconv.FormatOpus.DefaultBitrate(); got != 64 {
		t.Errorf("opus default 64k, got %d", got)
	}
	if got := audioconv.FormatVorbis.DefaultBitrate(); got != 80 {
		t.Errorf("vorbis default 80k, got %d", got)
	}
	if got := audioconv.FormatMP3.DefaultBitrate(); got != 96 {
		t.Errorf("mp3 default 96k, got %d", got)
	}
	if got := audioconv.FormatAAC.DefaultBitrate(); got != 96 {
		t.Errorf("aac default 96k, got %d", got)
	}
}

func writeAudioFile(t *testing.T, dir, name string, size int) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	b := make([]byte, size)
	copy(b, "OggS")
	if err := os.WriteFile(filepath.Join(dir, name), b, 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestPurgeDeadFormats(t *testing.T) {
	dir := t.TempDir()
	writeAudioFile(t, filepath.Join(dir, "bgm"), "Theme1.ogg", 100)
	writeAudioFile(t, filepath.Join(dir, "bgm"), "Theme1.m4a", 90)
	writeAudioFile(t, filepath.Join(dir, "bgm"), "Theme1.mp3", 80)
	writeAudioFile(t, filepath.Join(dir, "bgm"), "Theme1.wav", 70)
	writeAudioFile(t, filepath.Join(dir, "se"), "Blip.wav", 60) // sin hermano .ogg: NO se purga
	writeAudioFile(t, filepath.Join(dir, "se"), "Cursor.ogg", 50)

	// dry-run: cuenta sin borrar
	purged, st := audioconv.PurgeDeadFormats(dir, []string{".ogg"}, true)
	if st.Files != 3 {
		t.Fatalf("dry-run debería contar 3 (m4a+mp3+wav de Theme1), got %d", st.Files)
	}
	if st.Bytes != 90+80+70 {
		t.Errorf("bytes purgados: got %d", st.Bytes)
	}
	if _, err := os.Stat(filepath.Join(dir, "bgm", "Theme1.m4a")); err != nil {
		t.Fatal("dry-run no debe borrar")
	}
	if len(purged) != 3 {
		t.Errorf("lista de purgados: %v", purged)
	}

	// real: borra los tres duplicados, conserva .ogg y los huérfanos
	_, st2 := audioconv.PurgeDeadFormats(dir, []string{".ogg"}, false)
	if st2.Files != 3 {
		t.Fatalf("purga real: 3 ficheros, got %d", st2.Files)
	}
	for _, gone := range []string{"bgm/Theme1.m4a", "bgm/Theme1.mp3", "bgm/Theme1.wav"} {
		if _, err := os.Stat(filepath.Join(dir, filepath.FromSlash(gone))); !os.IsNotExist(err) {
			t.Errorf("debería estar borrado: %s", gone)
		}
	}
	for _, keep := range []string{"bgm/Theme1.ogg", "se/Blip.wav", "se/Cursor.ogg"} {
		if _, err := os.Stat(filepath.Join(dir, filepath.FromSlash(keep))); err != nil {
			t.Errorf("debería conservarse: %s (%v)", keep, err)
		}
	}
}

// TestPurgeDeadFormatsCrossFolder: bgm/A.m4a y se/A.ogg son sonidos
// DISTINTOS para el motor (resuelve por carpeta+nombre): la .m4a de bgm no
// se purga aunque exista una .ogg en se/.
func TestPurgeDeadFormatsCrossFolder(t *testing.T) {
	dir := t.TempDir()
	bgm := filepath.Join(dir, "bgm")
	se := filepath.Join(dir, "se")
	writeAudioFile(t, bgm, "A.ogg", 10)
	writeAudioFile(t, bgm, "A.m4a", 10) // hermano bgm/A.ogg: purga
	writeAudioFile(t, se, "A.ogg", 10)
	writeAudioFile(t, se, "A.m4a", 10) // hermano se/A.ogg: purga
	writeAudioFile(t, se, "B.m4a", 10) // sin se/B.ogg: NO se purga (bgm/B.ogg no cuenta)

	_, st := audioconv.PurgeDeadFormats(dir, []string{".ogg"}, false)
	if st.Files != 2 {
		t.Fatalf("deben purgarse SOLO las .m4a con hermano en su misma carpeta (bgm/A + se/A): %d", st.Files)
	}
	for _, keep := range []string{"bgm/A.ogg", "se/A.ogg", "se/B.m4a"} {
		if _, err := os.Stat(filepath.Join(dir, filepath.FromSlash(keep))); err != nil {
			t.Errorf("debe conservarse %s: %v", keep, err)
		}
	}
	if _, err := os.Stat(filepath.Join(se, "A.m4a")); !os.IsNotExist(err) {
		t.Errorf("se/A.m4a tenía hermano se/A.ogg: debe purgarse")
	}
}

func TestPurgeDeadFormatsNoKeepList(t *testing.T) {
	dir := t.TempDir()
	writeAudioFile(t, dir, "A.ogg", 10)
	writeAudioFile(t, dir, "A.m4a", 10)
	// lista vacía: no purga nada (la lógica del llamador decide)
	if _, st := audioconv.PurgeDeadFormats(dir, nil, false); st.Files != 0 {
		t.Errorf("sin keepExts no se purga: %+v", st)
	}
	if _, err := os.Stat(filepath.Join(dir, "A.m4a")); err != nil {
		t.Errorf("A.m4a no debería tocarse: %v", err)
	}
}

func TestAutoKeepExts(t *testing.T) {
	if got := audioconv.AutoKeepExts(false); len(got) != 1 || got[0] != ".ogg" {
		t.Errorf("escritorio → [.ogg], got %v", got)
	}
	if got := audioconv.AutoKeepExts(true); len(got) != 2 || got[0] != ".ogg" || got[1] != ".m4a" {
		t.Errorf("web → [.ogg .m4a] (Safari), got %v", got)
	}
}
