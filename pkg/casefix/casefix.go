// Package casefix crea alias de mayúsculas/minúsculas para imágenes cuyo
// nombre en disco difiere del que el juego pide en runtime.
//
// Los juegos RPG Maker se autoran en Windows: el motor compone nombres con
// literales de plugin (MOG_SceneMenu pide "actor_" + actorId, y
// MOG_SceneMenu_FileRename traduce el comando del menú "ロード" al archivo
// "Load") y NTFS resuelve la petición contra un archivo "Actor_1.png" sin
// protestar. En un release Linux (ext4, sensible a mayúsculas) esa petición
// es un 404: el menú abre sin retratos y el error.log se llena de "fallo al
// cargar imagen: img/menus/faces/faces3/actor_1.avif".
//
// Tres patrones de detección, todos sobre el corpus (js/ + data/):
//
//  1. Wrappers de ImageManager: `ImageManager.foo = function (f) { …
//     this.loadBitmap('img/x/y/', f …) }` fija foo→carpeta; una llamada
//     `ImageManager.foo("head" + expr)` revela la cabeza del nombre que el
//     runtime compondrá en ESA carpeta.
//  2. Composición directa: `.loadX('img/x/y/', "head" + expr`.
//  3. Literales completos: cualquier literal entrecomillado (incluidos los
//     valores escapados de parámetros JSON-en-JSON como \"loadFile\":
//     \"Load\") que coincide case-insensitive con un archivo de img/ con
//     otro caso.
//
// Para cada match se crea un ENLACE DURO junto al original con el caso
// pedido: cero bytes extra (el 7z deduplica por contenido) y estable entre
// ejecuciones. El juego pide siempre el mismo nombre, así que el alias
// cubre tanto el engine wry (protocolo rpgmv://) como el CEF (file://,
// que no pasa por el fallback del servidor).
//
// Fix es idempotente (un alias existente no se re-crea ni se cuenta) y se
// ejecuta tras la poda: solo se aliasean archivos que sobrevivieron.
package casefix

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

// Report resume una pasada de casefix.
type Report struct {
	// Aliases son los enlaces creados: "img/a/b/actor_1.avif -> Actor_1.avif".
	Aliases []string `json:"aliases"`
	// Wrappers cuenta los wrappers ImageManager detectados.
	Wrappers int `json:"wrappers"`
	// Heads cuenta las composiciones (carpeta, cabeza) analizadas.
	Heads int `json:"heads"`
	// Literals cuenta los literales completos con variante de caso probados.
	Literals int `json:"literals"`
}

// Summary renders a short human-readable summary.
func (r *Report) Summary() string {
	if len(r.Aliases) == 0 {
		return "sin conflictos de mayúsculas/minúsculas"
	}
	list := r.Aliases
	if len(list) > 6 {
		list = append(append([]string{}, list[:6]...), "…")
	}
	return fmt.Sprintf("%d alias de mayúsculas (%s)", len(r.Aliases), strings.Join(list, ", "))
}

// imgExts son las extensiones de imagen tras la conversión (y sin convertir).
var imgExts = map[string]bool{".avif": true, ".png": true, ".jpg": true, ".jpeg": true}

// nameChars describe los caracteres de un nombre/carpeta de asset mediante
// una clase NEGADA ([^"\\\s] = todo salvo comillas, barra invertida y
// espacios de control): así los literales con caracteres multibyte
// (コマンド japonés) y espacios normales entran sin enumerar rangos UTF-8,
// que el regexp de Go no admite por bytes.
const nameClass = `[^"\\\n\r]`

// wrapperDefRe fija la carpeta de un helper de ImageManager:
//
//	ImageManager.loadMenusFaces3 = function (filename) {
//	    return this.loadBitmap('img/menus/faces/faces3/', filename, 0, true);
//	};
var wrapperDefRe = regexp.MustCompile(
	`ImageManager\.(\w+)\s*=\s*function\s*\([^)]*\)\s*\{[^{}]*?` +
		`\.load\w*\s*\(\s*['"]((?:img)/` + nameClass + `+?)['"]\s*,`)

// directComposeRe empareja carpeta y cabeza en una sola llamada:
//
//	this.loadBitmap('img/menus/main/commands/', "Com_" + name)
var directComposeRe = regexp.MustCompile(
	`\.load\w*\s*\(\s*['"]((?:img)/` + nameClass + `+?)['"]\s*,\s*` +
		`["']([^"'\n]{1,60})["']\s*\+`)

// callHeadRe captura cualquier llamada con literal+expresión; la carpeta
// sale del mapa de wrappers:
//
//	ImageManager.loadMenusFaces3("actor_" + this._actor._actorId)
var callHeadRe = regexp.MustCompile(
	`\b(\w+)\s*\(\s*["']([^"'\n]{1,60})["']\s*\+`)

// literalRe extrae literales entrecomillados de hasta 80 chars.
var literalRe = regexp.MustCompile(`"([^"\n]{1,80})"`)

// unescapeJs deshace los escapes de cadenas JSON-en-JSON de plugins.js: los
// valores de parámetros llegan como "[\"{\\\"loadFile\\\":\\\"Load\\\"}\"]"
// (JSON escapado dentro de JSON). Aplicado dos veces deja los literales
// internos en su forma legible ("Load") para que literalRe los capture.
// Solo se usa para EXTRAER literales, jamás para reescribir el archivo.
func unescapeJs(s string) string {
	for round := 0; round < 2; round++ {
		if !strings.Contains(s, `\"`) && !strings.Contains(s, `\\`) {
			break
		}
		s = strings.NewReplacer(`\"`, `"`, `\\`, `\`).Replace(s)
	}
	return s
}

// Fix analiza js/ y data/ del proyecto en root y crea los alias de caso
// necesarios dentro de img/. Ver la doc del package para los patrones.
func Fix(root string) (*Report, error) {
	rep := &Report{}

	corpus := buildCorpus(root)
	// los literales se extraen de una copia des-escapada: los parámetros de
	// plugins llegan como JSON-en-JSON y el literal "Load" real aparece como
	// \\\"Load\\\" — inaccesible para literalRe sobre el corpus crudo.
	litCorpus := unescapeJs(corpus)

	// 1) índice de disco: carpeta (slash, tal cual) -> base -> ruta real.
	type diskEntry struct{ path string }
	disk := map[string]map[string]diskEntry{} // "img/a/b" -> "name" -> entry
	_ = filepath.WalkDir(filepath.Join(root, "img"), func(p string, d fs.DirEntry, err error) error {
		if err != nil || !d.Type().IsRegular() {
			return nil
		}
		ext := strings.ToLower(filepath.Ext(p))
		if !imgExts[ext] {
			return nil
		}
		rel, rerr := filepath.Rel(root, p)
		if rerr != nil {
			return nil
		}
		dir := filepath.ToSlash(filepath.Dir(rel))
		base := strings.TrimSuffix(filepath.Base(p), filepath.Ext(p))
		if disk[dir] == nil {
			disk[dir] = map[string]diskEntry{}
		}
		disk[dir][base] = diskEntry{path: p}
		return nil
	})

	// 2) wrappers: nombre -> carpeta.
	wrappers := map[string]string{}
	for _, m := range wrapperDefRe.FindAllStringSubmatch(corpus, -1) {
		wrappers[m[1]] = normalizeFolder(m[2])
	}
	rep.Wrappers = len(wrappers)

	// 3) composiciones (carpeta, cabeza): directas y vía wrapper.
	type headRef struct{ folder, head string }
	var heads []headRef
	for _, m := range directComposeRe.FindAllStringSubmatch(corpus, -1) {
		heads = append(heads, headRef{normalizeFolder(m[1]), m[2]})
	}
	for _, m := range callHeadRe.FindAllStringSubmatch(corpus, -1) {
		if folder, ok := wrappers[m[1]]; ok {
			heads = append(heads, headRef{folder, m[2]})
		}
	}
	rep.Heads = len(heads)

	// 4) literales completos: lower(literal) -> variantes de caso (cap 8).
	variants := map[string][]string{}
	for _, m := range literalRe.FindAllStringSubmatch(litCorpus, -1) {
		lit := m[1]
		low := strings.ToLower(lit)
		v := variants[low]
		found := false
		for _, x := range v {
			if x == lit {
				found = true
				break
			}
		}
		if !found && len(v) < 8 {
			variants[low] = append(v, lit)
		}
	}

	linkAlias := func(target, aliasPath string) (bool, error) {
		if err := os.Link(target, aliasPath); err != nil {
			if os.IsExist(err) {
				return false, nil
			}
			return false, fmt.Errorf("casefix: %s: %w", aliasPath, err)
		}
		return true, nil
	}

	// 5a) alias por composición: en la carpeta del wrapper, cada archivo
	// cuya base empieza (case-insensitive) por la cabeza recibe un alias
	// cabeza + resto-de-la-base-con-su-caso-original. Si el alias coincide
	// con el nombre real, os.Link devuelve EEXIST y no cuenta.
	for _, h := range heads {
		files := disk[h.folder]
		if files == nil {
			continue
		}
		lowHead := strings.ToLower(h.head)
		for base, e := range files {
			if !strings.HasPrefix(strings.ToLower(base), lowHead) {
				continue
			}
			alias := h.head + base[len(h.head):]
			if alias == base {
				continue
			}
			aliasPath := filepath.Join(filepath.Dir(e.path), alias+releaseExt(e.path))
			created, err := linkAlias(e.path, aliasPath)
			if err != nil {
				return nil, err
			}
			if created {
				rep.Aliases = append(rep.Aliases,
					h.folder+"/"+alias+" → "+base+extOf(e.path))
			}
		}
	}

	// 5b) alias por literal completo: para cada archivo de img/, si algún
	// literal del corpus tiene su mismo nombre en otro caso, se crea el
	// alias con el caso del literal en la MISMA carpeta del archivo.
	for dir, files := range disk {
		for base, e := range files {
			for _, lit := range variants[strings.ToLower(base)] {
				if lit == base {
					continue // el caso exacto ya existe como nombre
				}
				aliasPath := filepath.Join(filepath.Dir(e.path), lit+releaseExt(e.path))
				created, err := linkAlias(e.path, aliasPath)
				if err != nil {
					return nil, err
				}
				if created {
					rep.Aliases = append(rep.Aliases,
						dir+"/"+lit+" → "+base+extOf(e.path))
				}
				break // un alias por variante basta
			}
		}
	}

	sort.Strings(rep.Aliases)
	return rep, nil
}

// buildCorpus concatena js/**.js, data/*.json e index.html (mismo corpus
// que assetaudit/refrewrite, para ver las mismas referencias).
func buildCorpus(root string) string {
	var sb strings.Builder
	add := func(p string) {
		b, err := os.ReadFile(p)
		if err == nil {
			sb.Write(b)
			sb.WriteByte('\n')
		}
	}
	_ = filepath.WalkDir(filepath.Join(root, "js"), func(p string, d fs.DirEntry, err error) error {
		if err == nil && d.Type().IsRegular() && strings.EqualFold(filepath.Ext(p), ".js") {
			add(p)
		}
		return nil
	})
	_ = filepath.WalkDir(filepath.Join(root, "data"), func(p string, d fs.DirEntry, err error) error {
		if err == nil && d.Type().IsRegular() && strings.EqualFold(filepath.Ext(p), ".json") {
			add(p)
		}
		return nil
	})
	add(filepath.Join(root, "index.html"))
	return sb.String()
}

func normalizeFolder(f string) string {
	f = strings.ReplaceAll(f, "\\", "/")
	for strings.Contains(f, "//") {
		f = strings.ReplaceAll(f, "//", "/")
	}
	return strings.Trim(f, "/ ")
}

// releaseExt devuelve la extensión que el runtime pedirá para el archivo:
// .avif cuando la conversión AVIF está activa (el .png original desaparece
// del release), si no la extensión actual del archivo.
func releaseExt(p string) string {
	if strings.EqualFold(filepath.Ext(p), ".avif") {
		return ".avif"
	}
	// sin conversión: el alias mantiene la extensión del original
	return filepath.Ext(p)
}

func stripExt(p string) string {
	return strings.TrimSuffix(p, filepath.Ext(p))
}

func extOf(p string) string {
	return strings.ToLower(filepath.Ext(p))
}
