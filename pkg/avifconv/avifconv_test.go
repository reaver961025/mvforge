package avifconv_test

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/reaver961025/mvforge/internal/fixture"
	"github.com/reaver961025/mvforge/pkg/avifconv"
)

// fakeAvifenc writes a shell/bat script that records its arguments and
// "converts" by copying the input to the output.
func fakeAvifenc(t *testing.T) *avifconv.Binary {
	t.Helper()
	dir := t.TempDir()
	name := "avifenc"
	if runtime.GOOS == "windows" {
		name = "avifenc.exe"
	}
	script := "#!/bin/sh\necho \"$@\" > \"" + filepath.Join(dir, "last-args.txt") + "\"\ncp \"$5\" \"$6\" 2>/dev/null || cp \"${@: -1}\" ... \n"
	// robust: last two args are input/output
	script = "#!/bin/sh\nprintf '%s\\n' \"$@\" > \"" + filepath.Join(dir, "last-args.txt") + "\"\nfor a in \"$@\"; do :; done\n"
	// simpler: parse args, -- in out
	script = `#!/bin/bash
printf '%s\n' "$@" > "` + filepath.Join(dir, "last-args.txt") + `"
n=$(( $# - 1 ))
in="${!n}"
out="${!#}"
cp "$in" "$out"
echo "avifenc(faux) done"
`
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return &avifconv.Binary{Dir: dir, GOOS: runtime.GOOS, GOArch: runtime.GOARCH}
}

func TestFakeBinaryConverts(t *testing.T) {
	b := fakeAvifenc(t)
	m := fixture.New(t.TempDir())
	src := filepath.Join(m.Root, "img", "pictures", "Scene1.png")
	dst := filepath.Join(m.Root, "img", "pictures", "Scene1.avif")
	if err := b.Convert(context.Background(), src, dst, avifconv.Options{Quality: 85, Effort: 4}); err != nil {
		t.Fatalf("Convert: %v", err)
	}
	if _, err := os.Stat(dst); err != nil {
		t.Fatalf("dst missing: %v", err)
	}
	args, _ := os.ReadFile(filepath.Join(b.Dir, "last-args.txt"))
	got := string(args)
	// quality 85 -> quantizer 9
	for _, want := range []string{"--min", "9", "--max", "9", "-s", "4", "-y", "420"} {
		if !strings.Contains(got, want) {
			t.Errorf("args %q missing %q", got, want)
		}
	}
}

func TestQualityQuantizerMapping(t *testing.T) {
	cases := map[int]int{100: 0, 90: 6, 85: 9, 75: 16, 50: 32, 0: 63}
	for q, qp := range cases {
		if got := avifconv.QualityToQuantizer(q); got != qp {
			t.Errorf("q%d -> qp %d, want %d", q, got, qp)
		}
	}
}

func TestQuality100Uses444(t *testing.T) {
	if avifconv.DefaultChroma(100) != "444" || avifconv.DefaultChroma(90) != "444" {
		t.Error(">=90 should be 444")
	}
	if avifconv.DefaultChroma(75) != "420" {
		t.Error("<90 should be 420")
	}
}

func TestConvertTreePerFolderQualityAndDelete(t *testing.T) {
	b := fakeAvifenc(t)
	m := fixture.New(t.TempDir())
	img := filepath.Join(m.Root, "img")
	res, err := b.ConvertTree(context.Background(), img, 2, 4, func(rel string) int {
		if strings.HasPrefix(rel, "pictures/") {
			return 75
		}
		return 100
	}, true, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(res) != 7 {
		t.Fatalf("results = %d, want 7", len(res))
	}
	for _, r := range res {
		if r.Err != nil {
			t.Errorf("%s: %v", r.Src, r.Err)
		}
		if _, err := os.Stat(r.Dst); err != nil {
			t.Errorf("missing %s", r.Dst)
		}
		if _, err := os.Stat(r.Src); !os.IsNotExist(err) {
			t.Errorf("orig not deleted: %s", r.Src)
		}
		if strings.HasPrefix(r.Subfolder, "pictures") && r.Quality != 75 {
			t.Errorf("pictures quality = %d", r.Quality)
		}
		if !strings.HasPrefix(r.Subfolder, "pictures") && r.Quality != 100 {
			t.Errorf("%s quality = %d", r.Subfolder, r.Quality)
		}
	}
	// second run: everything already converted, no errors, originals gone
	res2, err := b.ConvertTree(context.Background(), img, 2, 4, func(string) int { return 100 }, false, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range res2 {
		if r.Err != nil {
			t.Errorf("re-run %s: %v", r.Src, r.Err)
		}
	}
}

func TestFindMissing(t *testing.T) {
	t.Setenv("MVFORGE_THIRD_PARTY", t.TempDir())
	if _, err := avifconv.Find("plan9", "amd64"); err == nil {
		t.Fatal("expected ErrNoBinary")
	}
}

func TestFindRealVendorLayout(t *testing.T) {
	dir := t.TempDir()
	plat := avifconv.PlatformDir("linux", "amd64")
	bd := filepath.Join(dir, "avifenc", plat)
	os.MkdirAll(bd, 0o755)
	exe := filepath.Join(bd, "avifenc")
	os.WriteFile(exe, []byte("#!/bin/sh\n"), 0o755)
	t.Setenv("MVFORGE_THIRD_PARTY", dir)
	b, err := avifconv.Find("linux", "amd64")
	if err != nil {
		t.Fatalf("Find: %v", err)
	}
	if b.ExePath() != exe {
		t.Errorf("ExePath = %s, want %s", b.ExePath(), exe)
	}
}
