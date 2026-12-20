// Package engine modela los motores de juego que mvforge sabe procesar.
//
// mvforge nació alrededor de RPG Maker MV y buena parte de su valor (AVIF,
// Opus, poda, reescritura de referencias, empaquetado) no es específico de
// ese motor: convertir imágenes o audio para ahorrar espacio es común a
// varios juegos. La parte que SÍ cambia por motor es el conocimiento
// intrínseco: cómo detectar el proyecto, qué scripts componen el core,
// cómo construye URLs el ImageManager, qué formatos de audio pide en cada
// plataforma, qué carpetas de assets existen más allá de img/ y audio/.
//
// Ese conocimiento vive aquí, en Spec: una descripción declarativa por
// motor que el resto de mvforge consume sin importar cuál sea. Añadir un
// motor nuevo = escribir un Spec (un archivo) y registrarlo; ningún
// paquete de transformación necesita cambios.
//
// Detect() prueba los Spec registrados por prioridad (más específico
// primero: MZ antes que MV, porque comparten index.html + js/ + data/ y
// el discriminador real es el archivo de core) y devuelve el Project ya
// ligado a su motor.
package engine

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// ID identifica un motor de forma estable (se usa en config, CLI, JSON).
type ID string

// Motores registrados.
const (
	MV ID = "mv"
	MZ ID = "mz"
)

// String implementa fmt.Stringer.
func (i ID) String() string { return string(i) }

// Spec describe un motor de juego soportado.
type Spec struct {
	// ID del motor ("mv", "mz", …).
	ID ID
	// Name legible ("RPG Maker MV").
	Name string
	// Priority ordena la detección: menor = antes. Los motores que
	// comparten layout (MV y MZ tienen index.html + js/ + data/) deben
	// discriminar por el archivo de core; el más específico se prueba
	// primero.
	Priority int
	// CoreFiles son los archivos del core del motor relativos a la raíz
	// (js/rpg_core.js en MV; js/rmmz_core.js… en MZ). La presencia de
	// TODOS confirma el motor.
	CoreFiles []string
	// ManagersFile es el archivo que define los managers (loaders de
	// imágenes/audio) del motor, relativo a la raíz.
	ManagersFile string
	// IndexHTML es el punto de entrada HTML relativo a la raíz.
	IndexHTML string
	// AssetDirs son las carpetas de assets del proyecto relativas a la
	// raíz, sin barra final ("img", "audio", "effects", "fonts",
	// "movies"). La copia a staging enlaza en duro las pesadas (img/,
	// audio/) y la auditoría/poda escanea las que declara el motor.
	AssetDirs []string
	// ImageDir es la carpeta de imágenes ("img" en ambos RPG Maker).
	ImageDir string
	// AudioDir es la carpeta de audio ("audio" en ambos RPG Maker).
	AudioDir string
	// ImageLoaderPattern es la expresión regular que reconoce la
	// construcción de URL del ImageManager del motor, con ${1} apuntando
	// al prefijo y ${2} a la comilla de apertura del sufijo de extensión.
	// Ver refrewrite: la misma regex sirve para parchear el core y los
	// plugins que copian el patrón.
	ImageLoaderPattern string
	// ImageLoaderReplace reemplaza el sufijo '.png' por '.avif' en los
	// puntos que la pattern captura.
	ImageLoaderReplace string
	// AudioFileExtPattern reconoce la extensión que AudioManager pide por
	// defecto ('.ogg' y '.m4a' en MV; solo '.ogg' en MZ) dentro del
	// cuerpo de audioFileExt, para reescribirla al formato final del
	// release.
	AudioFileExtLiterals []string
	// DefaultAudioExt es la extensión de audio por defecto del motor en
	// escritorio (".ogg" en ambos).
	DefaultAudioExt string
	// AudioExts son las extensiones que el motor puede pedir según
	// plataforma/webview (MV: .ogg y .m4a; MZ: solo .ogg — Safari se
	// apaña con libs/vorbisdecoder.js, que decodifica vorbis dentro del
	// .ogg, pero NO opus).
	AudioExts []string
	// RecommendedAudioFormats son los formatos de transcodificación que
	// el motor carga sin parche de extensión (viajan dentro de .ogg).
	// MZ excluye "opus" porque su decodificador de respaldo (WASM) solo
	// entiende vorbis.
	RecommendedAudioFormats []string
	// ImageExtensions son las extensiones de imagen origen (para la
	// conversión AVIF y la reescritura de literales).
	ImageExtensions []string
	// SystemFolderKeep marca carpetas que la auditoría siempre conserva
	// porque el motor hardcodea sus archivos (img/system en ambos).
	SystemFolderKeep []string
	// AudioDirsInside son las subcarpetas estándar de audio/ (bgm, bgs,
	// me, se) — informativo para la auditoría.
	AudioDirsInside []string
	// EncryptExts mapea las extensiones cifradas del motor a su
	// equivalente en claro (MV y MZ comparten el formato RPGMV).
	EncryptExts map[string]string
	// DetectFn valida que la raíz dada es un proyecto de este motor
	// (además de los CoreFiles) y devuelve la señal de versión del
	// editor para diagnose.
	DetectFn func(root string) (detected bool, signal string)
	// MetaFn extrae título, dimensiones e icono del proyecto (cada motor
	// guarda estos datos en un sitio distinto: MV en package.json, MZ en
	// data/System.json).
	MetaFn func(root string) (title string, w, h int, icon string)
}

// registry ordena los Spec registrados por prioridad de detección.
var registry []*Spec

// Register añade un Spec al registro. Se llama desde de los init() de
// cada motor (mv.go, mz.go). Duplicar un ID entra en pánico: es un error
// de programación, no de usuario.
func Register(s *Spec) {
	for _, r := range registry {
		if r.ID == s.ID {
			panic(fmt.Sprintf("engine: doble registro del motor %s", s.ID))
		}
	}
	registry = append(registry, s)
	sort.SliceStable(registry, func(i, j int) bool { return registry[i].Priority < registry[j].Priority })
}

// Registered devuelve los Spec registrados en orden de prioridad.
func Registered() []*Spec { return registry }

// Get devuelve el Spec del motor pedido (nil si no existe).
func Get(id ID) *Spec {
	for _, s := range registry {
		if s.ID == id {
			return s
		}
	}
	return nil
}

// ErrUnsupported es el error cuando ningún motor registrado reconoce el
// directorio.
var ErrUnsupported = errors.New("engine: el directorio no es un proyecto soportado (RPG Maker MV o MZ)")

// Project es un proyecto de juego detectado, ligado a su motor.
type Project struct {
	// Root es el directorio del proyecto (el que contiene index.html).
	Root string `json:"root"`
	// Engine del proyecto (ID: "mv" | "mz" | …).
	Engine ID `json:"engine"`
	// EngineName legible ("RPG Maker MZ").
	EngineName string `json:"engine_name"`
	// Title del juego.
	Title string `json:"title"`
	// Width/Height de la ventana del juego.
	Width  int `json:"width"`
	Height int `json:"height"`
	// Icon de la ventana, relativo a Root ("" si no hay).
	Icon string `json:"icon,omitempty"`
	// Signal es la evidencia de detección (p. ej. "js/rmmz_core.js"),
	// útil en diagnose y en mensajes de error.
	Signal string `json:"signal,omitempty"`
}

// Spec devuelve el Spec del motor del proyecto.
func (p *Project) Spec() *Spec {
	if p == nil {
		return nil
	}
	return Get(p.Engine)
}

// Images devuelve todos los archivos de imagen (png/jpg/jpeg) bajo la
// carpeta de imágenes del motor, recursivo.
func (p *Project) Images() []string {
	spec := p.Spec()
	dir := "img"
	if spec != nil && spec.ImageDir != "" {
		dir = spec.ImageDir
	}
	return FilterExt(Files(filepath.Join(p.Root, dir)), ".png", ".jpg", ".jpeg")
}

// Audio devuelve todos los archivos de audio bajo la carpeta de audio del
// motor, recursivo.
func (p *Project) Audio() []string {
	spec := p.Spec()
	dir := "audio"
	if spec != nil && spec.AudioDir != "" {
		dir = spec.AudioDir
	}
	return FilterExt(Files(filepath.Join(p.Root, dir)), ".ogg", ".m4a", ".wav", ".mp3")
}

// DataFiles devuelve todos los JSON bajo data/.
func (p *Project) DataFiles() []string {
	return FilterExt(Files(filepath.Join(p.Root, "data")), ".json")
}

// JSFiles devuelve todos los JS bajo js/ (core, libs y plugins).
func (p *Project) JSFiles() []string {
	return FilterExt(Files(filepath.Join(p.Root, "js")), ".js")
}

// Detect encuentra el proyecto de juego dentro de path: la raíz misma o
// un www/ anidado (algunos empaquetados NW.js meten todo el juego ahí).
// Devuelve el Project ligado al primer Spec que reconozca el layout.
func Detect(path string) (*Project, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	info, err := os.Stat(abs)
	if err != nil {
		return nil, err
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("%w: %s no es un directorio", ErrUnsupported, abs)
	}

	for _, base := range []string{abs, filepath.Join(abs, "www")} {
		for _, s := range registry {
			if ok, signal := matches(s, base); ok {
				return newProject(s, base, signal)
			}
		}
	}
	return nil, fmt.Errorf("%w: %s", ErrUnsupported, abs)
}

// matches comprueba si root satisface un Spec: todos los CoreFiles
// presentes (o la señal custom de DetectFn si el Spec la define). Un
// CoreFile puede ser archivo o directorio (data/).
func matches(s *Spec, root string) (bool, string) {
	if s.DetectFn != nil {
		return s.DetectFn(root)
	}
	for _, f := range s.CoreFiles {
		if !pathExists(filepath.Join(root, f)) {
			return false, ""
		}
	}
	return true, strings.Join(s.CoreFiles, ", ")
}

func newProject(s *Spec, root, signal string) (*Project, error) {
	p := &Project{
		Root:       root,
		Engine:     s.ID,
		EngineName: s.Name,
		Title:      "Game",
		Width:      816,
		Height:     624,
		Signal:     signal,
	}
	if s.MetaFn != nil {
		if t, w, h, icon := s.MetaFn(root); t != "" || w > 0 || h > 0 || icon != "" {
			if t != "" {
				p.Title = t
			}
			if w > 0 {
				p.Width = w
			}
			if h > 0 {
				p.Height = h
			}
			p.Icon = icon
		}
	}
	return p, nil
}

func pathExists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}
