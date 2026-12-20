package webviewcheck

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// buildFakeELF writes a minimal 64-bit little-endian ELF with a PT_DYNAMIC
// carrying DT_NEEDED entries and a string table, using file-offset strtab
// (like the real jammy lib does after relocation).
func buildFakeELF(t *testing.T, needed []string, strtabIsVaddr bool) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "libfake.so")

	strtab := []byte{0}
	offsets := make([]int, len(needed))
	for i, n := range needed {
		offsets[i] = len(strtab)
		strtab = append(strtab, []byte(n)...)
		strtab = append(strtab, 0)
	}

	const ehSize = 64
	const phSize = 56
	// program headers: [0]=PT_LOAD (covers whole file), [1]=PT_DYNAMIC
	dynamicOff := int64(ehSize + 2*phSize)
	dynSize := int64(16 * (len(needed) + 3)) // NEEDED* + DT_STRTAB + DT_STRSZ + DT_NULL
	strtabOff := dynamicOff + dynSize
	fileSize := strtabOff + int64(len(strtab))

	buf := make([]byte, fileSize)
	// e_ident
	copy(buf[0:4], "\x7fELF")
	buf[4] = 2 // ELFCLASS64
	buf[5] = 1 // ELFDATA2LSB
	// e_type (2 = EXEC), e_machine (62 = x86-64), e_version
	// e_phoff at 0x20
	le64(buf[0x20:0x28], uint64(ehSize))
	// e_ehsize(0x34), e_phentsize(0x36), e_phnum(0x38)
	le16(buf[0x34:0x36], ehSize)
	le16(buf[0x36:0x38], phSize)
	le16(buf[0x38:0x3a], 2)

	// PH[0]: PT_LOAD covering the file (offset 0, vaddr 0x400000)
	ph0 := buf[ehSize:]
	le32(ph0[0:4], 1) // PT_LOAD
	le64(ph0[8:16], 0)
	le64(ph0[16:24], 0x400000)
	le64(ph0[32:40], uint64(fileSize))

	// PH[1]: PT_DYNAMIC
	ph1 := buf[ehSize+phSize:]
	le32(ph1[0:4], 2)                   // PT_DYNAMIC
	le64(ph1[8:16], uint64(dynamicOff)) // p_offset
	vaddr := strtabOff
	if strtabIsVaddr {
		vaddr = 0x400000 + strtabOff
	}

	d := buf[dynamicOff:]
	for i, n := range needed {
		le64(d[0:8], 1) // DT_NEEDED
		le64(d[8:16], uint64(offsets[i]))
		_ = n
		d = d[16:]
	}
	le64(d[0:8], 5) // DT_STRTAB
	le64(d[8:16], uint64(vaddr))
	d = d[16:]
	le64(d[0:8], 10) // DT_STRSZ
	le64(d[8:16], uint64(len(strtab)))
	d = d[16:]
	le64(d[0:8], 0) // DT_NULL

	copy(buf[strtabOff:], strtab)

	if err := os.WriteFile(path, buf, 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func le64(b []byte, v uint64) {
	for i := 0; i < 8; i++ {
		b[i] = byte(v >> (8 * i))
	}
}
func le32(b []byte, v uint32) {
	for i := 0; i < 4; i++ {
		b[i] = byte(v >> (8 * i))
	}
}
func le16(b []byte, v uint16) {
	for i := 0; i < 2; i++ {
		b[i] = byte(v >> (8 * i))
	}
}

func TestParseNeededFileOffset(t *testing.T) {
	p := buildFakeELF(t, []string{"libavif.so.16", "libjpeg.so.8", "libc.so.6"}, false)
	got, err := parseNeeded(p)
	if err != nil {
		t.Fatalf("parseNeeded: %v", err)
	}
	want := "libavif.so.16 libc.so.6 libjpeg.so.8" // parseNeeded ordena
	if strings.Join(got, " ") != want {
		t.Errorf("got %v, want %v", got, want)
	}
	if !hasLibPrefix(got, "libavif.so") {
		t.Error("hasLibPrefix falló")
	}
}

func TestParseNeededVaddrStrtab(t *testing.T) {
	p := buildFakeELF(t, []string{"libwebp.so.7"}, true)
	got, err := parseNeeded(p)
	if err != nil {
		t.Fatalf("parseNeeded(vaddr): %v", err)
	}
	if len(got) != 1 || got[0] != "libwebp.so.7" {
		t.Errorf("got %v", got)
	}
}

func TestParseNeededNotELF(t *testing.T) {
	p := filepath.Join(t.TempDir(), "x.txt")
	os.WriteFile(p, []byte("nope"), 0o644)
	if _, err := parseNeeded(p); err == nil {
		t.Error("esperaba error")
	}
}

func TestFindInLdconfigOutput(t *testing.T) {
	out := "\tlibwebkit2gtk-4.1.so.0 (libc6,x86-64) => /usr/lib/x86_64-linux-gnu/libwebkit2gtk-4.1.so.0\n\tlibc.so.6 => /lib/x86_64-linux-gnu/libc.so.6\n"
	if got := findInLdconfigOutput(out, "libwebkit2gtk-4.1.so.0"); got != "/usr/lib/x86_64-linux-gnu/libwebkit2gtk-4.1.so.0" {
		t.Errorf("got %q", got)
	}
}

func TestVerLT(t *testing.T) {
	cases := []struct {
		a, b string
		want bool
	}{
		{"2.36", "2.40", true},
		{"2.40", "2.40", false},
		{"2.46.6", "2.40", false},
		{"2.9", "2.40", true},
		{"", "2.40", true},
	}
	for _, c := range cases {
		if got := verLT(c.a, c.b); got != c.want {
			t.Errorf("verLT(%q,%q) = %v, want %v", c.a, c.b, got, c.want)
		}
	}
}

func TestCleanPkgVersion(t *testing.T) {
	if got := cleanPkgVersion("2.46.6-1ubuntu1.22.04.1"); got != "2.46.6" {
		t.Errorf("got %q", got)
	}
	if got := cleanPkgVersion("2.48.3+dfsg"); got != "2.48.3" {
		t.Errorf("got %q", got)
	}
}

func TestCheckLinuxRuns(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("linux only")
	}
	r := Check()
	t.Log(r.Summary())
	if r.Platform != "linux" {
		t.Errorf("Platform = %q", r.Platform)
	}
	// The sandbox tiene webkit2gtk-4.1 (Debian trixie); si no, aún así
	// debe devolver instrucciones y no fallar.
	if r.Found && r.Version == "" {
		t.Log("versión desconocida (gestor de paquetes no disponible)")
	}
}
