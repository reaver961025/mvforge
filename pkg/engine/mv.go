// Adaptador RPG Maker MV. El Spec concentra todo lo que mvforge sabía de
// MV disperso en pkg/mvproject, pkg/refrewrite y pkg/assetaudit: la
// construcción de URLs del ImageManager (encodeURIComponent + '.png'),
// el audioFileExt con doble literal '.ogg'/'.m4a' según el webview, y
// package.json como fuente de título/tamaño/icono.
package engine

import (
	"os"
	"path/filepath"
	"strings"
)

func init() {
	Register(&Spec{
		ID:       MV,
		Name:     "RPG Maker MV",
		Priority: 100,
		// index.html + js/main.js + data/ también lo cumple MZ: el
		// discriminador real es el archivo de core. MZ (priority 10) se
		// prueba antes y con rpg_core.js presente este Spec confirma MV.
		CoreFiles:    []string{"index.html", "js/main.js", "js/rpg_core.js", "data"},
		ManagersFile: "js/rpg_managers.js",
		IndexHTML:    "index.html",
		AssetDirs:    []string{"img", "audio"},
		ImageDir:     "img",
		AudioDir:     "audio",
		// ImageManager.loadBitmap: folder + encodeURIComponent(filename) + '.png'
		// (los tres puntos de entrada load/reserve/request y las copias de
		// plugins). ${1} = prefijo, ${2} = comilla de apertura.
		ImageLoaderPattern: `(encodeURIComponent\((?:filename|name)\)\s*\+\s*)(['"])\.png['"]`,
		ImageLoaderReplace: `${1}${2}.avif${2}`,
		// AudioManager.audioFileExt devuelve '.ogg' o '.m4a' según el
		// webview: ambos literales se reescriben al formato final.
		AudioFileExtLiterals: []string{".ogg", ".m4a"},
		DefaultAudioExt:      ".ogg",
		AudioExts:            []string{".ogg", ".m4a"},
		// opus/vorbis viajan dentro de .ogg sin parche; mp3/aac parchean
		// audioFileExt.
		RecommendedAudioFormats: []string{"opus", "vorbis", "mp3", "aac"},
		ImageExtensions:         []string{".png", ".jpg", ".jpeg"},
		SystemFolderKeep:        []string{"img/system"},
		AudioDirsInside:         []string{"bgm", "bgs", "me", "se"},
		EncryptExts: map[string]string{
			".rpgmvp": ".png",
			".rpgmvo": ".ogg",
			".rpgmvm": ".m4a",
		},
		MetaFn: mvMeta,
	})
}

// mvMeta extrae los metadatos de un proyecto MV: <title> del index.html
// y package.json (window.title/width/height/icon), como hacía
// mvproject.Detect.
func mvMeta(root string) (title string, w, h int, icon string) {
	title = ExtractTitle(filepath.Join(root, "index.html"))
	var pkg struct {
		Window struct {
			Title  string  `json:"title"`
			Width  float64 `json:"width"`
			Height float64 `json:"height"`
			Icon   string  `json:"icon"`
		} `json:"window"`
	}
	if readJSON(filepath.Join(root, "package.json"), &pkg) {
		if s := strings.TrimSpace(pkg.Window.Title); s != "" {
			title = s
		}
		if pkg.Window.Width > 0 {
			w = int(pkg.Window.Width)
		}
		if pkg.Window.Height > 0 {
			h = int(pkg.Window.Height)
		}
		icon = pkg.Window.Icon
	}
	return title, w, h, icon
}

// mvRootLegacy es el chequeo de layout del viejo mvproject (index.html +
// js/main.js + data/), usado por DetectLegacyMV en tests y diagnose para
// distinguir "no es un proyecto" de "es un proyecto de otro motor".
func mvRootLegacy(dir string) bool {
	for _, f := range []string{"index.html", "js/main.js", "data"} {
		if st, err := os.Stat(filepath.Join(dir, f)); err != nil || st.IsDir() && f != "data" {
			return false
		}
	}
	return true
}
