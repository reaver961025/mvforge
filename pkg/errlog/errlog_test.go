package errlog_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/reaver961025/mvforge/internal/fixture"
	"github.com/reaver961025/mvforge/pkg/errlog"
	"github.com/reaver961025/mvforge/pkg/mvproject"
)

func TestInjectAddsPluginAndManifest(t *testing.T) {
	m := fixture.New(t.TempDir())
	changed, err := errlog.Inject(m.Root)
	if err != nil {
		t.Fatalf("Inject: %v", err)
	}
	if !changed {
		t.Fatal("debió escribir algo")
	}

	// plugin file
	p := filepath.Join(m.Root, "js", "plugins", errlog.PluginFile)
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatalf("plugin no escrito: %v", err)
	}
	src := string(b)
	for _, want := range []string{"mvforge_error_log", "unhandledrejection", "SceneManager.catchException", "stack"} {
		if !strings.Contains(src, want) {
			t.Errorf("plugin sin %q", want)
		}
	}

	// manifest
	mb, _ := os.ReadFile(filepath.Join(m.Root, "js", "plugins.js"))
	if !strings.Contains(string(mb), `"name":"MVForgeErrorLogger"`) {
		t.Errorf("plugins.js sin entrada:\n%s", mb)
	}
	// sigue siendo sintaxis JS razonable: termina en ];
	if !strings.HasSuffix(strings.TrimSpace(string(mb)), "];") {
		t.Errorf("plugins.js quedó malformado:\n%s", mb)
	}

	// index.html bootstrap
	ib, _ := os.ReadFile(filepath.Join(m.Root, "index.html"))
	if !strings.Contains(string(ib), "mvforge-bootstrap") {
		t.Errorf("index.html sin bootstrap:\n%s", ib)
	}

	// el proyecto sigue siendo detectable y el plugin aparece en la lista
	proj, err := mvproject.Detect(m.Root)
	if err != nil {
		t.Fatal(err)
	}
	if !proj.HasPlugin(errlog.PluginName) {
		t.Errorf("HasPlugin(%q) = false; plugins=%v", errlog.PluginName, proj.PluginNames())
	}
}

func TestInjectIdempotent(t *testing.T) {
	m := fixture.New(t.TempDir())
	if _, err := errlog.Inject(m.Root); err != nil {
		t.Fatal(err)
	}
	changed, err := errlog.Inject(m.Root)
	if err != nil {
		t.Fatal(err)
	}
	if changed {
		t.Error("segunda inyección no debía cambiar nada")
	}
	mb, _ := os.ReadFile(filepath.Join(m.Root, "js", "plugins.js"))
	if strings.Count(string(mb), "MVForgeErrorLogger") != 1 {
		t.Errorf("plugin duplicado en manifest:\n%s", mb)
	}
}

func TestManifestEntryOrder(t *testing.T) {
	m := fixture.New(t.TempDir())
	if _, err := errlog.Inject(m.Root); err != nil {
		t.Fatal(err)
	}
	mb, _ := os.ReadFile(filepath.Join(m.Root, "js", "plugins.js"))
	src := string(mb)
	// la entrada nueva va al final del array, después de SomePlugin
	iSome := strings.Index(src, `"SomePlugin"`)
	iForge := strings.Index(src, `"MVForgeErrorLogger"`)
	if iSome < 0 || iForge < 0 || iForge < iSome {
		t.Errorf("orden inesperado en plugins.js:\n%s", src)
	}
}

func TestBootstrapInHead(t *testing.T) {
	m := fixture.New(t.TempDir())
	if _, err := errlog.Inject(m.Root); err != nil {
		t.Fatal(err)
	}
	ib, _ := os.ReadFile(filepath.Join(m.Root, "index.html"))
	src := string(ib)
	iHead := strings.Index(strings.ToLower(src), "<head>")
	iBoot := strings.Index(src, "mvforge-bootstrap")
	iBody := strings.Index(strings.ToLower(src), "</head>")
	if iHead < 0 || iBoot < 0 || iBoot < iHead || (iBody >= 0 && iBoot > iBody) {
		t.Errorf("bootstrap mal ubicado:\n%s", src)
	}
	// el JS crudo debe quedar dentro de un <script>: sin etiquetas el
	// navegador lo pintaría como texto plano en el body (regresión 0.8.0)
	iScript := strings.Index(src, "<script>")
	iScriptEnd := strings.LastIndex(src, "</script>")
	if iScript < 0 || iBoot < iScript || iBoot > iScriptEnd {
		t.Errorf("bootstrap fuera de <script>:\n%s", src)
	}
}
