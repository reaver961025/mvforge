package patches

import (
	"embed"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/reaver961025/mvforge/pkg/errlog"
)

//go:embed resolution.js preloader.js nwshim.js winpaths.js
var assets embed.FS

func mustRead(name string) string {
	b, err := assets.ReadFile(name)
	if err != nil {
		panic(err)
	}
	return string(b)
}

// errlogPatch wraps the existing error-logger injection as a registry entry.
// Its on/off state follows the legacy [error_log] config switch.
// v1.2.0 (mvforge 0.15.0): única ruta de escritura error.log junto al
// ejecutable (fuera de www/) — eliminada la rama NW.js que duplicaba cada
// entrada en www/error.log — y el hook de Bitmap._onError ya no registra
// fallos que el fallback .avif del protocolo resuelve (re-check HEAD del
// gemelo .avif antes de registrar).
func errlogPatch() *Patch {
	return &Patch{
		ID:          "errlog",
		Name:        "registro de errores en runtime",
		Description: "Escribe error.log con stack traces junto al ejecutable (plugin + arranque temprano en index.html). Controlado por [error_log] enabled. v1.2: una sola ruta de log (junto al ejecutable) y sin falsos fallos .png resueltos por el fallback .avif.",
		Version:     "1.2.0",
		DefaultOn:   true,
		Apply: func(root string) (bool, error) {
			return errlog.Inject(root)
		},
	}
}

// resolutionPatch restores NW.js parity for runtimes without Node (cef,
// wry): it enables the engine's own stretch mode (Graphics scale-to-fit)
// plus crisp pixel CSS. It overrides no engine function beyond wrapping
// Graphics._defaultStretchMode, so it cannot conflict with legacy plugins.
func resolutionPatch() *Patch {
	return &Patch{
		ID:          "resolution",
		Name:        "resolución correcta (modo stretch del motor)",
		Description: "Paridad NW.js: el canvas escala a la ventana con aspecto preservado (el motor queda en escala fija 1.0 sin Node y se recorta en la ventana del launcher CEF). Pixel crisp incluido.",
		Version:     "2.0.0",
		AlwaysOn:    true,
		Apply: func(root string) (bool, error) {
			return WritePlugin(root, "MVForgeResolution.js", mustRead("resolution.js"),
				"MVForgeResolution", "NW.js stretch-mode parity: scale-to-fit canvas, crisp pixels (mvforge patch)")
		},
	}
}

// nwshimPatch installs the NW.js/Node compatibility layer into <head> (before
// any game script). v2 (0.13.0): in the cef runtime — which has no native
// process — it defines require('fs'/'path'/'nw.gui'/'os'/'util') and
// window.process so Utils.isNwjs() is true and legacy plugins take their
// NW.js code path: fs read is REAL (sync XHR against file:// thanks to the
// launcher's --allow-universal-access-from-files), writes go to an overlay
// persisted in the CEF profile (localStorage of userdata/). In the wry
// runtime the native node_compat layer (taurin) already provides require,
// so the shim detects a pre-existing require and stands down (it only
// guards the gap).
func nwshimPatch() *Patch {
	return &Patch{
		ID:          "nwshim",
		Name:        "shim require()/process NW.js (capa Node para plugins)",
		Description: "Define require('fs'/'path'/'nw.gui') y window.process antes que el juego: los plugins NW.js funcionan sin guards. En cef, fs de lectura real vía file:// y escritura persistida en el perfil; en wry la capa nativa node_compat de taurin manda y el shim cede. v2.3: el global nw se garantiza SIEMPRE — si el runtime wry ya definió require (nwshim cede) pero no expuso window.nw, se expone desde el require existente; NW.js real hace lo mismo. v2.1: fallback de audio — un XHR a un SE/BGM ausente del proyecto responde 200 con un OGG silencioso embebido (sin overlay de Loading Error con Retry).",
		Version:     "2.3.0",
		AlwaysOn:    true,
		Apply: func(root string) (bool, error) {
			return injectHeadScript(root, "mvforge-nwshim", mustRead("nwshim.js"))
		},
	}
}

// winpathsPatch normalizes Windows-style separators in the fs/path modules
// plugins obtain through require(). The mvforge runtimes (wry, cef) serve
// the game through a virtual filesystem whose paths always use '/', on
// every target platform, so plugins written only for NW.js on Windows
// ('img\\ui\\Portraits\\') fail their existence checks outside Windows.
// Always-on: it changes no engine behavior beyond making path inputs
// separator-agnostic.
func winpathsPatch() *Patch {
	return &Patch{
		ID:          "winpaths",
		Name:        "rutas normalizadas por plataforma (separadores Windows→'/')",
		Description: "Envuelve require('fs')/require('path') y normaliza '\\'→'/' en las rutas de entrada, en todas las plataformas destino: los plugins escritos solo para NW.js/Windows (p. ej. path.join(base, 'img\\\\ui\\\\Portraits\\\\' + file)) funcionan en el FS virtual de wry/cef sin tocar los scripts del juego.",
		Version:     "1.0.0",
		AlwaysOn:    true,
		Apply: func(root string) (bool, error) {
			return injectHeadScript(root, "mvforge-winpaths", mustRead("winpaths.js"))
		},
	}
}

// preloadPatch is the aggressive preloading patch: a build-time manifest of
// every surviving image plus a runtime plugin that preloads them in the
// background so bitmaps come from cache instead of hitching mid-game.
func preloadPatch() *Patch {
	return &Patch{
		ID:          "preload",
		Name:        "precarga agresiva de gráficos",
		Description: "Genera img/mvforge_manifest.json (solo imágenes que sobreviven a la poda) y precarga los bitmaps en segundo plano, de uno en uno.",
		Version:     "1.0.0",
		Apply: func(root string) (bool, error) {
			if err := writeManifest(root); err != nil {
				return false, err
			}
			return WritePlugin(root, "MVForgePreloader.js", mustRead("preloader.js"),
				"MVForgePreloader", "Aggressive background image preloading from mvforge manifest (mvforge patch)")
		},
	}
}

// writeManifest scans <root>/img/<subfolder>/*.png|jpg and writes
// <root>/img/mvforge_manifest.json with the survivor list.
func writeManifest(root string) error {
	imgDir := filepath.Join(root, "img")
	entries, err := os.ReadDir(imgDir)
	if os.IsNotExist(err) {
		return os.WriteFile(filepath.Join(imgDir, "mvforge_manifest.json"), []byte("{}"), 0o644)
	}
	if err != nil {
		return err
	}
	manifest := map[string][]string{}
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		files, err := os.ReadDir(filepath.Join(imgDir, e.Name()))
		if err != nil {
			continue
		}
		var names []string
		for _, f := range files {
			n := f.Name()
			if f.IsDir() {
				continue
			}
			ext := strings.ToLower(filepath.Ext(n))
			// acepta .png/.jpg (sin conversión) y .avif (tras el paso AVIF
			// del pipeline); el nombre lógico es el mismo para el runtime.
			if ext != ".png" && ext != ".jpg" && ext != ".avif" {
				continue
			}
			names = append(names, strings.TrimSuffix(n, filepath.Ext(n)))
		}
		sort.Strings(names)
		if len(names) > 0 {
			manifest[e.Name()] = names
		}
	}
	var b strings.Builder
	b.WriteString("{")
	first := true
	keys := make([]string, 0, len(manifest))
	for k := range manifest {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		if !first {
			b.WriteString(",")
		}
		first = false
		b.WriteString(`"` + k + `":[`)
		for i, n := range manifest[k] {
			if i > 0 {
				b.WriteString(",")
			}
			b.WriteString(`"` + n + `"`)
		}
		b.WriteString("]")
	}
	b.WriteString("}\n")
	return os.WriteFile(filepath.Join(imgDir, "mvforge_manifest.json"), []byte(b.String()), 0o644)
}
