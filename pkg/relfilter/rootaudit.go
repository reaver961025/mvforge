package relfilter

import (
	"os"
	"path/filepath"
	"strings"
)

// textExts son las extensiones que se escanean al buscar referencias a un
// fichero suelto de la raíz (código, datos y configuración del motor). Los
// árboles binarios grandes (img/, audio/, movies/) no aportan referencias
// de texto y se saltan por rendimiento.
var textExts = map[string]bool{
	".js": true, ".html": true, ".json": true, ".css": true,
	".txt": true, ".xml": true, ".csv": true, ".md": true,
}

// alwaysKeepRoot son los ficheros de la raíz que el motor MV necesita sin
// condición (el punto de entrada). Todo lo demás se audita: si ningún texto
// del juego menciona su nombre exacto, es dato accesorio del proyecto de
// entrada (presets del generador del editor, notas del autor, restos de
// tooling) y no debe llegar al release.
var alwaysKeepRoot = map[string]bool{
	"index.html": true,
}

// maxTextFile limita la lectura individual del haystack (los bundles de js
// pueden pesar varios MB; nada legítimo de referencia pasa de 32 MB).
const maxTextFile = 32 << 20

// AuditRootFiles elimina del staging los ficheros sueltos de la RAÍZ del
// juego que ningún texto del proyecto referencia (por nombre exacto). El
// motor solo pide index.html; el resto — presets del generador de
// personajes del editor (p. ej. Claire.json), notas, manifest de NW.js ya
// filtrado… — es peso muerto que delataba el proyecto de desarrollo. Los
// directorios no se tocan (los estándares js/ data/ img/ audio/ fonts/
// icon/ movies/ effects/ save/ y cualquier carpeta propia de un plugin se
// quedan: solo se audita la profundidad 0, donde el riesgo de romper el
// juego es cero para ficheros sin referencia).
//
// report recibe una línea por fichero eliminado (para el log del pipeline).
// Devuelve los nombres eliminados en orden.
func AuditRootFiles(root string, report func(msg string)) []string {
	// 1) haystack: contenido concatenado de todos los textos del juego
	// (js/, data/, index.html y cualquier otra carpeta con ficheros de
	// texto; saltando img/audio/movies).
	var hay strings.Builder
	_ = filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			switch d.Name() {
			case "img", "audio", "movies", ".mvforge-cache":
				if p != root {
					return filepath.SkipDir
				}
			}
			return nil
		}
		if !textExts[strings.ToLower(filepath.Ext(d.Name()))] {
			return nil
		}
		if st, err := d.Info(); err != nil || st.Size() > maxTextFile {
			return nil
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return nil
		}
		hay.Write(b)
		hay.WriteByte('\n')
		return nil
	})
	haystack := hay.String()

	// 2) candidatos: ficheros regulares de la raíz que no son del motor
	entries, err := os.ReadDir(root)
	if err != nil {
		return nil
	}
	var removed []string
	for _, e := range entries {
		if e.IsDir() || !e.Type().IsRegular() {
			continue
		}
		name := e.Name()
		if alwaysKeepRoot[name] || IsJunkFile(name) {
			continue // index.html se queda; la basura ya la filtra copyTree
		}
		if strings.Contains(haystack, name) {
			continue // referenciado en algún texto del juego: es del juego
		}
		p := filepath.Join(root, name)
		if err := os.Remove(p); err == nil {
			removed = append(removed, name)
			if report != nil {
				report("root-audit: " + name + " no es referenciado por el juego (dato accesorio del proyecto de entrada) — eliminado del release")
			}
		}
	}
	return removed
}
