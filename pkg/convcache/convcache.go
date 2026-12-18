// Package convcache guarda conversiones AVIF y Opus entre builds: el paso
// más caro del pipeline (AVIF effort alto puede tardar minutos por imagen)
// se ejecuta una sola vez por (archivo, calidad, effort, versión de
// codificador) y los builds siguientes reutilizan el resultado aunque el
// staging sea efímero o cambie la variante de distribución.
//
// El caché vive JUNTO al proyecto convertido — nunca DENTRO del árbol del
// juego (el que contiene index.html) — por dos razones: (1) una copia a
// staging/release nunca debe arrastrarlo (el release de un juego llevó una
// vez 88 MB de caché dentro de www/), y (2) el proyecto del autor queda
// limpio. Por defecto es <padre-del-root>/.mvforge-cache (v0.14.3: el root
// detectado puede ser <repo>/www y el caché acaba en <repo>/.mvforge-cache);
// se puede fijar con [conversions] cache_dir o la env MVFORGE_CACHE_DIR.
// No vive en `~/.cache` porque las herramientas de "liberar espacio" lo
// purgan y regenerar 600 imágenes no es gratis. Layout:
//
//      <cache-dir>/
//        avif/<sha>.avif          — salida codificada
//        avif/<sha>.json          — {key, bytes, mtime}
//        audio/<sha>.ogg        (opus y vorbis viajan en .ogg; mp3 → .mp3, aac → .m4a)
//        audio/<sha>.json
//
// La clave (ver Key) mezcla el hash del contenido de origen con los
// parámetros que alteran la salida: calidad y effort para AVIF (y versión
// de avifenc, porque una versión nueva del codificador puede cambiar
// bitstream), bitrate/versión para Opus. Un parámetro distinto = clave
// distinta = entrada de caché distinta: nunca se reusa una conversión hecha
// con otros ajustes.
package convcache

import (
        "crypto/sha256"
        "encoding/hex"
        "encoding/json"
        "fmt"
        "io"
        "os"
        "path/filepath"
        "strings"
        "time"
)

// DefaultAvifQuality / DefaultOpusBitrate documentan los parámetros por
// defecto cuando el llamador no impone uno concreto.
const (
        DefaultAvifQuality = 100
        DefaultOpusBitrate = "96"
)

// EnvCacheDir es la variable de entorno que fija la ubicación del caché de
// conversiones (prioridad máxima salvo [conversions] cache_dir del toml).
const EnvCacheDir = "MVFORGE_CACHE_DIR"

// ResolveDir elige la raíz del caché de conversiones para un juego con root
// gameRoot. Orden: dir explícito ([conversions] cache_dir; relativo → al
// root del juego), env MVFORGE_CACHE_DIR, y por último FUERA del árbol del
// juego: <padre-del-root>/.mvforge-cache. Un caché dentro del árbol (p. ej.
// <repo>/www/.mvforge-cache cuando el root detectado es www/) acabó una vez
// empaquetado dentro de www/ del release — de ahí la regla de oro: el caché
// nunca vive donde viva index.html.
func ResolveDir(gameRoot, cfgDir string) string {
        if d := strings.TrimSpace(cfgDir); d != "" {
                if !filepath.IsAbs(d) {
                        d = filepath.Join(gameRoot, d)
                }
                return filepath.Clean(d)
        }
        if d := strings.TrimSpace(os.Getenv(EnvCacheDir)); d != "" {
                return filepath.Clean(d)
        }
        return filepath.Join(filepath.Dir(gameRoot), ".mvforge-cache")
}

// Key identifica una conversión de forma reproducible. Solo entra lo que
// cambia la salida: contenido del origen, calidad, effort y versión del
// codificador.
type Key struct {
        Kind    string `json:"kind"`    // "avif" | "opus" | "vorbis" | "mp3" | "aac"
        SrcHash string `json:"src"`     // sha256 del archivo fuente
        Params  string `json:"params"`  // "q=<q>;e=<effort>" o "br=<bitrate>"
        Encoder string `json:"encoder"` // versión del codificador
}

// String serializa la clave para nombrar la entrada (hex del JSON canónico).
func (k Key) String() string {
        b, _ := json.Marshal(k)
        sum := sha256.Sum256(b)
        return hex.EncodeToString(sum[:])
}

// HashFile devuelve el sha256 del contenido de p (streaming, sin cargar
// el archivo entero en memoria).
func HashFile(p string) (string, error) {
        f, err := os.Open(p)
        if err != nil {
                return "", err
        }
        defer f.Close()
        h := sha256.New()
        if _, err := io.Copy(h, f); err != nil {
                return "", err
        }
        return hex.EncodeToString(h.Sum(nil)), nil
}

// Cache is a persistent conversion cache rooted at a directory OUTSIDE the
// game tree (see package doc).
type Cache struct {
        dir string
}

// meta es la ficha de la entrada de caché (se escribe junto al resultado).
type meta struct {
        Key       string    `json:"key"`
        Source    string    `json:"source"` // nombre base del origen (solo diagnostico)
        Bytes     int64     `json:"bytes"`
        CreatedAt time.Time `json:"created_at"`
}

// OpenRoot devuelve el caché enraizado en dir (crea el árbol si no
// existe). dir es la raíz del caché YA RESUELTA — el llamador (pipeline,
// convert) aplica la política de ubicación: nunca dentro del árbol del
// juego.
func OpenRoot(dir string) (*Cache, error) {
        root := dir
        for _, sub := range []string{"avif", "audio"} {
                if err := os.MkdirAll(filepath.Join(root, sub), 0o755); err != nil {
                        return nil, err
                }
        }
        return &Cache{dir: root}, nil
}

// Open devuelve el caché colocado junto al proyecto: en <projectDir>/. 
// (compatibilidad: los tests y el doctor lo usan). Para builds reales el
// pipeline resuelve una ubicación fuera del árbol del juego y llama a
// OpenRoot.
func Open(projectDir string) (*Cache, error) {
        return OpenRoot(filepath.Join(projectDir, ".mvforge-cache"))
}

// Dir returns the cache root (diagnostics/doctor y limpieza manual).
func (c *Cache) Dir() string { return c.dir }

// subdirFor maps a Key.Kind to its subdirectory: "avif" → avif/; todos
// los formatos de audio (opus/vorbis/mp3/aac) → audio/ (el nombre del paso
// del pipeline, no el del formato).
func subdirFor(kind string) string {
        switch kind {
        case "opus", "vorbis", "mp3", "aac":
                return "audio"
        }
        return "avif"
}

// Get devuelve la ruta del resultado cacheado para k si existe y está
// íntegro (tamaño > 0). El llamador la copia a su destino.
func (c *Cache) Get(k Key) (string, error) {
        base := filepath.Join(c.dir, subdirFor(k.Kind), k.String())
        ext := extFor(k.Kind)
        out := base + ext
        st, err := os.Stat(out)
        if err != nil || st.Size() == 0 {
                return "", nil // Miss: sin entrada (o corrupta) — cache miss normal
        }
        return out, nil
}

// Put instala src como el resultado de k (copia: el original sigue
// perteneciendo al caller) y escribe la ficha .json.
func (c *Cache) Put(k Key, src, origName string) error {
        base := filepath.Join(c.dir, subdirFor(k.Kind), k.String())
        ext := extFor(k.Kind)
        dst := base + ext
        if err := os.MkdirAll(filepath.Dir(base), 0o755); err != nil {
                return err
        }
        if err := copyOrMove(src, dst); err != nil {
                return fmt.Errorf("convcache: %w", err)
        }
        st, err := os.Stat(dst)
        if err != nil {
                return err
        }
        m := meta{Key: k.String(), Source: filepath.Base(origName), Bytes: st.Size(), CreatedAt: time.Now().UTC()}
        jb, _ := json.Marshal(m)
        if err := os.WriteFile(base+".json", jb, 0o644); err != nil {
                return err
        }
        return nil
}

// SizeBytes suma el tamaño de las entradas (para doctor y avisos de
// limpieza). Recorre las subcarpetas por extensión de salida
// (.avif/.ogg/.mp3/.m4a): los formatos de audio se guardan bajo audio/ y
// "avif" bajo avif/.
func (c *Cache) SizeBytes() int64 {
        var total int64
        for _, sub := range []string{"avif", "audio"} {
                entries, _ := os.ReadDir(filepath.Join(c.dir, sub))
                for _, e := range entries {
                        if info, err := e.Info(); err == nil && !e.IsDir() && !strings.HasSuffix(e.Name(), ".json") {
                                total += info.Size()
                        }
                }
        }
        return total
}

// Prune borra las entradas cuyo JSON de ficha ya no existe (restos de
// builds abortados). Devuelve los bytes liberados.
func (c *Cache) Prune() int64 {
        var freed int64
        for _, sub := range []string{"avif", "audio"} {
                entries, _ := os.ReadDir(filepath.Join(c.dir, sub))
                for _, e := range entries {
                        if e.IsDir() || strings.HasSuffix(e.Name(), ".json") {
                                continue
                        }
                        // sin ficha .json al lado (mismo hash, extensión de salida):
                        // la entrada quedó huérfana de un build abortado
                        hasMeta := false
                        for _, ext := range []string{".avif", ".ogg", ".mp3", ".m4a"} {
                                base := strings.TrimSuffix(e.Name(), ext)
                                if base != e.Name() {
                                        if _, err := os.Stat(filepath.Join(c.dir, sub, base+".json")); err == nil {
                                                hasMeta = true
                                        }
                                }
                        }
                        if hasMeta {
                                continue
                        }
                        info, _ := e.Info()
                        if info != nil {
                                freed += info.Size()
                        }
                        os.Remove(filepath.Join(c.dir, sub, e.Name()))
                }
        }
        return freed
}

// extFor maps a Key.Kind to the extension of its cached output: opus y
// vorbis viajan dentro de un contenedor .ogg; mp3 → .mp3; aac → .m4a.
func extFor(kind string) string {
        switch kind {
        case "opus", "vorbis":
                return ".ogg"
        case "mp3":
                return ".mp3"
        case "aac":
                return ".m4a"
        }
        return ".avif"
}

// copyOrMove copia src a dst (nunca mueve: src sigue belongiendo al caller
// — por ejemplo el staging del build — y un rename entre filesystems
// fallaría de todos modos). -p no existe en cp interno: permisos normativos.
func copyOrMove(src, dst string) error {
        in, err := os.Open(src)
        if err != nil {
                return err
        }
        defer in.Close()
        tmp := dst + ".tmp"
        out, err := os.Create(tmp)
        if err != nil {
                return err
        }
        if _, err := io.Copy(out, in); err != nil {
                out.Close()
                os.Remove(tmp)
                return err
        }
        if err := out.Close(); err != nil {
                os.Remove(tmp)
                return err
        }
        return os.Rename(tmp, dst)
}
