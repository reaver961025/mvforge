// Package relfilter decide qué entradas de un árbol de juego RPG Maker MV
// jamás deben llegar a un release. El motor (js/main.js + index.html) solo
// consume: index.html, js/, data/, img/, audio/, fonts/, icon/, movies/,
// effects/ y save/. Todo lo demás que suele convivir en el proyecto — la
// caché de conversiones de mvforge (.mvforge-cache), ficheros markdown
// (README.md), manifiestos de Node (package.json, lockfiles, node_modules),
// metadatos de VCS y editor (.git, .vscode…), basura del SO (Thumbs.db,
// .DS_Store) y copias de seguridad (*.bak, *~) — es peso muerto: puede
// añadir cientos de MB al 7z y expone el entorno de desarrollo del autor.
//
// La regla general es deliberadamente agresiva con los ficheros ocultos:
// el motor de RPG Maker MV no pide NUNCA una ruta que empiece por punto,
// así que todo dotfile/dotdir es basura para el release. Los nombres
// visibles solo se filtran por listas explícitas (manifests de Node,
// markdown, editor files), nunca por heurística de extensión amplia, para
// no romper un plugin que pida un fichero legítimo en runtime.
package relfilter

import (
	"strings"
)

// junkDirs es el conjunto de directorios que nunca pertenecen a un juego
// publicado. Los que empiezan por punto los cubre isDot en IsJunkDir; aquí
// solo van los visibles.
var junkDirs = map[string]bool{
	"node_modules":   true, // dependencias npm del proyecto de desarrollo
	"__pycache__":    true, // restos de tooling python
	".mvforge-cache": true, // caché de conversiones de mvforge (defensa extra)
	"mvforge-cache":  true,
}

// junkFiles es el conjunto de ficheros (por nombre, case-insensitive) que
// nunca pertenecen a un release: manifiestos de Node/npm y basura del SO.
// package.json de MV solo lo lee mvproject.Detect() para el título/tamaño
// de la ventana ANTES de copiar a staging — el runtime (taurin) no lo usa.
var junkFiles = map[string]bool{
	"package.json":        true,
	"package-lock.json":   true,
	"npm-shrinkwrap.json": true,
	"yarn.lock":           true,
	"pnpm-lock.yaml":      true,
	"thumbs.db":           true,
	"desktop.ini":         true,
	"game.rpgproject":     true,
	"game.rmmzproject":    true,
}

// junkExts son extensiones de documentación/backup/editor: ficheros que el
// motor nunca carga. .md/.markdown cubren README/LICENCE/CHANGELOG de la
// carpeta del juego; *.rpgproject/*.rvdata2/*.rmmzproject son ficheros del
// editor (viven en la raíz del proyecto, no dentro de www/, pero se
// filtran también por si el deploy los arrastra); el resto son copias de
// seguridad y logs de desarrollo.
var junkExts = map[string]bool{
	".md":          true,
	".markdown":    true,
	".rpgproject":  true,
	".rmmzproject": true,
	".rvdata2":     true,
	".bak":         true,
	".orig":        true,
	".rej":         true,
	".tmp":         true,
	".log":         true,
}

// isDot reporta si el nombre es un dotfile/dotdir (.git, .gitignore,
// .mvforge-cache, .DS_Store, .vscode…). El motor de MV nunca pide rutas
// ocultas: fuera del release.
func isDot(name string) bool {
	return strings.HasPrefix(name, ".")
}

// IsJunkDir reports whether a directory with this name must be skipped
// entirely (caller: filepath.SkipDir) when copying a game tree into a
// release. Names are matched case-insensitively.
func IsJunkDir(name string) bool {
	if isDot(name) {
		return true
	}
	return junkDirs[strings.ToLower(name)]
}

// IsJunkFile reports whether a regular file with this name must never be
// copied into a release. Names are matched case-insensitively (ext incl.).
func IsJunkFile(name string) bool {
	if isDot(name) {
		return true
	}
	if junkFiles[strings.ToLower(name)] {
		return true
	}
	if junkExts[extOf(name)] {
		return true
	}
	// copias de estilo editor: fichero~ (emacs/gedit)
	return strings.HasSuffix(name, "~")
}

// extOf devuelve la extensión en minúsculas (la última porción tras el
// último punto).
func extOf(name string) string {
	i := strings.LastIndexByte(name, '.')
	if i < 0 {
		return ""
	}
	return strings.ToLower(name[i:])
}
