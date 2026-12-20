// Adaptador RPG Maker MZ (soporte inicial v0.15).
//
// Diferencias con MV verificadas contra el corescript oficial
// (rmmz_core.js / rmmz_managers.js):
//
//   - Detección: js/rmmz_core.js (+ rmmz_managers.js) en vez de
//     js/rpg_core.js; ambos motores comparten index.html + js/ + data/,
//     por eso MZ se registra con prioridad menor (se prueba antes).
//   - Imágenes: ImageManager.loadBitmap construye la URL como
//     folder + Utils.encodeURI(filename) + ".png" (MV usa
//     encodeURIComponent) — refrewrite parchea ese patrón.
//   - Audio: AudioManager.audioFileExt devuelve SIEMPRE ".ogg" (MV
//     alterna .ogg/.m4a según el webview). Safari sin OGG nativo se
//     apaña con libs/vorbisdecoder.js (WASM), que decodifica VORBIS:
//     por eso "opus" queda fuera de los formatos recomendados.
//   - Assets extra: effects/ (*.efkefc de Effekseer), fonts/ (tipos
//     cargados por FontManager.makeUrl sin extensión) y movies/
//     (*.webm/*.mp4) se declaran en AssetDirs y entran a la auditoría.
//   - Metadatos: el título y la resolución viven en data/System.json
//     (gameTitle, advanced.screenWidth/screenHeight); MZ no usa
//     package.json.
//   - Cifrado: idéntico al de MV (cabecera RPGMV + XOR de 16 bytes con
//     la clave de data/System.json) → rpgmvcrypt sirve tal cual.
package engine

import (
	"path/filepath"
	"strings"
)

func init() {
	Register(&Spec{
		ID:       MZ,
		Name:     "RPG Maker MZ",
		Priority: 10, // antes que MV: comparten layout, discrimina el core
		CoreFiles: []string{
			"index.html",
			"js/main.js",
			"js/rmmz_core.js",
			"js/rmmz_managers.js",
		},
		ManagersFile: "js/rmmz_managers.js",
		IndexHTML:    "index.html",
		AssetDirs:    []string{"img", "audio", "effects", "fonts", "movies"},
		ImageDir:     "img",
		AudioDir:     "audio",
		// ImageManager.loadBitmap: folder + Utils.encodeURI(filename) + ".png"
		ImageLoaderPattern: `(Utils\.encodeURI\((?:filename|name)\)\s*\+\s*)(['"])\.png['"]`,
		ImageLoaderReplace: `${1}${2}.avif${2}`,
		// AudioManager.audioFileExt = function() { return ".ogg"; }
		AudioFileExtLiterals: []string{".ogg"},
		DefaultAudioExt:      ".ogg",
		AudioExts:            []string{".ogg"},
		// vorbis (dentro de .ogg) es lo único que el fallback WASM de
		// Safari decodifica; mp3/aac requieren parche de audioFileExt.
		RecommendedAudioFormats: []string{"vorbis", "mp3", "aac"},
		ImageExtensions:         []string{".png", ".jpg", ".jpeg"},
		SystemFolderKeep:        []string{"img/system"},
		AudioDirsInside:         []string{"bgm", "bgs", "me", "se"},
		// Cifrado del editor MZ: mismo algoritmo que MV (cabecera RPGMV +
		// XOR de los primeros 16 bytes del cuerpo con la clave de
		// System.json — verificado contra rmmz_core.js
		// Decrypter.decryptArrayBuffer y contra un juego real), pero las
		// extensiones cifradas son la plana + "_" (img/aa01.png_,
		// audio/bgm/Theme1.ogg_).
		EncryptExts: map[string]string{
			".png_": ".png",
			".ogg_": ".ogg",
			".m4a_": ".m4a",
		},
		MetaFn: mzMeta,
	})
}

// mzMeta extrae los metadatos de un proyecto MZ desde data/System.json:
// gameTitle y advanced.screenWidth/screenHeight (falla suave: System.json
// corrupto degrada a los defaults 816x624 "Game").
func mzMeta(root string) (title string, w, h int, icon string) {
	var sys struct {
		GameTitle string `json:"gameTitle"`
		Advanced  struct {
			ScreenWidth  int `json:"screenWidth"`
			ScreenHeight int `json:"screenHeight"`
		} `json:"advanced"`
	}
	if !readJSON(filepath.Join(root, "data", "System.json"), &sys) {
		return "", 0, 0, ""
	}
	title = strings.TrimSpace(sys.GameTitle)
	w, h = sys.Advanced.ScreenWidth, sys.Advanced.ScreenHeight
	// MZ no declara icono de ventana en System.json (el icono va en el
	// paquete NW.js); "" es el valor correcto.
	return title, w, h, ""
}
