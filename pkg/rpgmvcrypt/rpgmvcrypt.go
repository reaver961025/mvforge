// Package rpgmvcrypt implements the RPG Maker MV asset encryption format:
// los archivos .rpgmvp (PNG), .rpgmvo (OGG) y .rpgmvm (M4A) son una cabecera
// RPGMV de 16 bytes seguida de los primeros 16 bytes del cuerpo XOR con la
// clave de 16 bytes que declara System.json (encryptionKey); el resto del
// archivo va en claro. Es exactamente el algoritmo de Decrypter.
// decryptArrayBuffer en js/rpg_core.js (MV 1.6.x), verificado contra el
// motor: SIGNATURE "RPGMV\0\0\0\0" + VER "000301" + REMAIN 5×0x00.
//
// La clave por defecto se lee de <raíz>/data/System.json, así que el flujo
// típico no necesita parámetros:
//
//	mvforge decrypt -project DIR   # rpgmvp/rpgmvo/rpgmvm → png/ogg/m4a
//	mvforge encrypt -project DIR   # png/ogg/m4a → rpgmvp/rpgmvo/rpgmvm
package rpgmvcrypt

import (
	"bytes"
	"context"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// HeaderLength es el tamaño de la cabecera RPGMV (y de la zona XOR del cuerpo).
const HeaderLength = 16

// Header es la cabecera exacta que escribe el exportador de MV: SIGNATURE
// ("RPGMV" + 4×0x00) + VER (0x000301) + REMAIN (5×0x00).
var Header = []byte{
	0x52, 0x50, 0x47, 0x4D, 0x56, 0x00, 0x00, 0x00,
	0x00, 0x03, 0x01,
	0x00, 0x00, 0x00, 0x00, 0x00,
}

// Key es la clave de cifrado de 16 bytes (encryptionKey en System.json).
type Key [HeaderLength]byte

// ParseKey convierte la clave hexadecimal de System.json (32 caracteres).
func ParseKey(s string) (Key, error) {
	var k Key
	b, err := hex.DecodeString(strings.ToLower(strings.TrimSpace(s)))
	if err != nil {
		return k, fmt.Errorf("clave encryptionKey no es hex válida: %w", err)
	}
	if len(b) != HeaderLength {
		return k, fmt.Errorf("clave encryptionKey debe medir %d bytes (%d caracteres hex), tiene %d",
			HeaderLength, HeaderLength*2, len(b))
	}
	copy(k[:], b)
	return k, nil
}

// systemInfo es el subconjunto de data/System.json que importa al cifrado.
type systemInfo struct {
	EncryptionKey      string `json:"encryptionKey"`
	HasEncryptedImages bool   `json:"hasEncryptedImages"`
	HasEncryptedAudio  bool   `json:"hasEncryptedAudio"`
	HasEncryptedMovies bool   `json:"hasEncryptedMovies"`
}

// LoadKey lee la clave de cifrado desde <root>/data/System.json.
func LoadKey(root string) (Key, error) {
	sys, err := LoadSystem(root)
	if err != nil {
		return Key{}, err
	}
	return sys.Key, nil
}

// System es lo que LoadSystem devuelve: la clave y las banderas del motor.
type System struct {
	Key                Key
	HasEncryptedImages bool
	HasEncryptedAudio  bool
	HasEncryptedMovies bool
}

// LoadSystem parsea <root>/data/System.json sin perder los campos restantes
// (los re-serializa al reescribir las banderas con UpdateSystemFlags).
func LoadSystem(root string) (*System, error) {
	path := filepath.Join(root, "data", "System.json")
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("no se pudo leer %s: %w", path, err)
	}
	var info systemInfo
	if err := json.Unmarshal(raw, &info); err != nil {
		return nil, fmt.Errorf("System.json inválido: %w", err)
	}
	k, err := ParseKey(info.EncryptionKey)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return &System{
		Key:                k,
		HasEncryptedImages: info.HasEncryptedImages,
		HasEncryptedAudio:  info.HasEncryptedAudio,
		HasEncryptedMovies: info.HasEncryptedMovies,
	}, nil
}

// UpdateSystemFlags reescribe hasEncryptedImages/hasEncryptedAudio en
// System.json para que el motor MV cargue assets planos (decrypt) o
// encriptados (encrypt) sin tocar nada más del archivo.
func UpdateSystemFlags(root string, encrypted bool) error {
	path := filepath.Join(root, "data", "System.json")
	raw, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("no se pudo leer %s: %w", path, err)
	}
	var doc map[string]any
	if err := json.Unmarshal(raw, &doc); err != nil {
		return fmt.Errorf("System.json inválido: %w", err)
	}
	doc["hasEncryptedImages"] = encrypted
	doc["hasEncryptedAudio"] = encrypted
	out, err := json.Marshal(doc)
	if err != nil {
		return err
	}
	return os.WriteFile(path, out, 0o644)
}

// Mode decide la dirección de la conversión.
type Mode string

const (
	// DecryptMode convierte rpgmvp/rpgmvo/rpgmvm a png/ogg/m4a.
	DecryptMode Mode = "decrypt"
	// EncryptMode convierte png/ogg/m4a a rpgmvp/rpgmvo/rpgmvm.
	EncryptMode Mode = "encrypt"
)

// plainExt mapea la extensión encriptada a la plana (y al revés vía
// encryptedExt). Las variantes con guion bajo (".png_", ".ogg_", ".m4a_")
// son la convención de herramientas de cifrado alternativas (p. ej. los
// juegos traducidos con Translator++ re-cifrados): misma cabecera RPGMV,
// extensión distinta.
var plainExt = map[string]string{
	".rpgmvp": ".png",
	".rpgmvo": ".ogg",
	".rpgmvm": ".m4a",
	".png_":   ".png",
	".ogg_":   ".ogg",
	".m4a_":   ".m4a",
}

// encryptedExt mapea la extensión plana a la encriptada.
var encryptedExt = map[string]string{
	".png": ".rpgmvp",
	".ogg": ".rpgmvo",
	".m4a": ".rpgmvm",
}

// magicPlain devuelve la firma esperada del formato plano de una extensión.
func magicPlain(ext string) []byte {
	switch ext {
	case ".png":
		return []byte{0x89, 0x50, 0x4E, 0x47, 0x0D, 0x0A, 0x1A, 0x0A}
	case ".ogg":
		return []byte("OggS")
	case ".m4a":
		return []byte("ftyp") // caja ftyp en el offset 4
	}
	return nil
}

func magicOK(data []byte, ext string) bool {
	m := magicPlain(ext)
	if m == nil {
		return false
	}
	off := 0
	if ext == ".m4a" {
		off = 4
	}
	if len(data) < off+len(m) {
		return false
	}
	return bytes.Equal(data[off:off+len(m)], m)
}

// Decrypt verifica la cabecera RPGMV y devuelve el cuerpo con los primeros
// 16 bytes XOR la clave (el resto va tal cual). No comprueba la magia del
// formato plano: para eso está ConvertBytes, que la valida con la clave.
func Decrypt(data []byte, k Key) ([]byte, error) {
	if len(data) < HeaderLength*2 {
		return nil, fmt.Errorf("archivo demasiado corto (%d bytes) para el formato RPGMV", len(data))
	}
	if !bytes.Equal(data[:HeaderLength], Header) {
		return nil, fmt.Errorf("cabecera RPGMV no coincide: %s", hex.EncodeToString(data[:HeaderLength]))
	}
	out := make([]byte, len(data)-HeaderLength)
	copy(out, data[HeaderLength:])
	for i := 0; i < HeaderLength; i++ {
		out[i] ^= k[i]
	}
	return out, nil
}

// Encrypt construye el archivo RPGMV: cabecera + primeros 16 bytes del cuerpo
// XOR la clave + resto en claro (inverso exacto de Decrypt).
func Encrypt(data []byte, k Key) []byte {
	out := make([]byte, 0, len(data)+HeaderLength)
	out = append(out, Header...)
	body := make([]byte, len(data))
	copy(body, data)
	for i := 0; i < HeaderLength && i < len(body); i++ {
		body[i] ^= k[i]
	}
	return append(out, body...)
}

// ConvertBytes convierte un archivo en memoria; srcExt es la extensión del
// archivo de origen (".rpgmvp", ".png", …) y determina las validaciones de
// magia: en DecryptMode comprueba que el resultado tenga la magia del formato
// plano (detecta claves erróneas); en EncryptMode valida la magia de entrada
// para no encriptar basura.
func ConvertBytes(data []byte, srcExt string, mode Mode, k Key) ([]byte, error) {
	switch mode {
	case DecryptMode:
		plain := plainExt[strings.ToLower(srcExt)]
		// Falso cifrado: extensión .ogg_/… con cuerpo YA plano (el autor
		// renombró sin cifrar; visto en audio/voice de juegos traducidos
		// con Translator++). Descifrar corrompería: XOR sobre datos
		// válidos. Se acepta tal cual — el motor pedirá la extensión plana.
		if magicPlain(plain) != nil && magicOK(data, plain) {
			return data, nil
		}
		out, err := Decrypt(data, k)
		if err != nil {
			return nil, err
		}
		if magicPlain(plain) != nil && !magicOK(out, plain) {
			return nil, fmt.Errorf("la clave no corresponde: %s descifra a bytes que no son %s válidos",
				srcExt, plain)
		}
		return out, nil
	case EncryptMode:
		ext := strings.ToLower(srcExt)
		if magicPlain(ext) == nil {
			return nil, fmt.Errorf("extensión sin magia conocida: %s", ext)
		}
		if !magicOK(data, ext) {
			return nil, fmt.Errorf("%s no parece un %s válido (magia no encontrada)", srcExt, ext)
		}
		return Encrypt(data, k), nil
	default:
		return nil, fmt.Errorf("modo desconocido: %q", mode)
	}
}

// ConvertFile convierte src a dst según el modo (la extensión de origen
// determina el formato; dst debe usar la extensión pareja ya calculada).
func ConvertFile(src, dst string, mode Mode, k Key) error {
	data, err := os.ReadFile(src)
	if err != nil {
		return err
	}
	out, err := ConvertBytes(data, filepath.Ext(src), mode, k)
	if err != nil {
		return err
	}
	return os.WriteFile(dst, out, 0o644)
}

// Options define una pasada de cifrado/descifrado sobre un proyecto MV.
type Options struct {
	// Root es la raíz del proyecto (la carpeta con index.html, js/, data/).
	Root string
	// Mode es la dirección: DecryptMode o EncryptMode.
	Mode Mode
	// Key es la clave de 16 bytes (de System.json o -key).
	Key Key
	// RemoveSource borra el archivo original tras convertirlo con éxito.
	RemoveSource bool
	// UpdateSystem ajusta hasEncryptedImages/hasEncryptedAudio en System.json.
	UpdateSystem bool
}

// Stats resume una pasada.
type Stats struct {
	Scanned      int      // archivos con extensión convertible encontrados
	Converted    int      // convertidos con éxito
	Skipped      int      // destino ya existía
	Failed       int      // errores
	FreedBytes   int64    // bytes de origen eliminados (RemoveSource)
	WrittenBytes int64    // bytes escritos en destino
	Failures     []string // hasta 200 detalles de error
}

// Summary es la línea que muestran CLI y MCP.
func (s Stats) Summary() string {
	return fmt.Sprintf("%d escaneados, %d convertidos, %d saltados, %d fallos, %.1f MB escritos",
		s.Scanned, s.Converted, s.Skipped, s.Failed, float64(s.WrittenBytes)/1048576)
}

// Run recorre img/ y audio/ del proyecto y convierte cada archivo según el
// modo (in place: mismo nombre base, extensión pareja). Es idempotente: los
// destinos ya existentes se saltan.
// HasEncrypted reporta si el proyecto en root contiene archivos con
// extensiones cifradas (rpgmvp/rpgmvo/rpgmvm o variantes png_/ogg_/m4a_).
// Es la señal para que el pipeline descifre el staging antes de convertir.
func HasEncrypted(root string) bool {
	for _, sub := range []string{"img", "audio"} {
		found := false
		_ = filepath.WalkDir(filepath.Join(root, sub), func(p string, d fs.DirEntry, err error) error {
			if err != nil || !d.Type().IsRegular() {
				return nil
			}
			if plainExt[strings.ToLower(filepath.Ext(p))] != "" {
				found = true
				return filepath.SkipAll
			}
			return nil
		})
		if found {
			return true
		}
	}
	return false
}

func Run(ctx context.Context, o Options) (Stats, error) {
	var st Stats
	for _, sub := range []string{"img", "audio"} {
		dir := filepath.Join(o.Root, sub)
		info, err := os.Stat(dir)
		if err != nil || !info.IsDir() {
			continue
		}
		err = filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() {
				return ctx.Err()
			}
			ext := strings.ToLower(filepath.Ext(p))
			var target string
			switch o.Mode {
			case DecryptMode:
				target = plainExt[ext]
			case EncryptMode:
				target = encryptedExt[ext]
			}
			if target == "" {
				return nil
			}
			st.Scanned++
			dst := strings.TrimSuffix(p, filepath.Ext(p)) + target
			if _, err := os.Stat(dst); err == nil {
				st.Skipped++
				return nil
			}
			if err := ConvertFile(p, dst, o.Mode, o.Key); err != nil {
				st.Failed++
				if len(st.Failures) < 200 {
					rel, _ := filepath.Rel(o.Root, p)
					st.Failures = append(st.Failures, fmt.Sprintf("%s: %v", rel, err))
				}
				return nil
			}
			if fi, err := os.Stat(dst); err == nil {
				st.WrittenBytes += fi.Size()
			}
			if o.RemoveSource {
				if fi, err := os.Stat(p); err == nil {
					st.FreedBytes += fi.Size()
				}
				if err := os.Remove(p); err != nil {
					return fmt.Errorf("no se pudo borrar el original %s: %w", p, err)
				}
			}
			st.Converted++
			return ctx.Err()
		})
		if err != nil {
			return st, err
		}
	}
	if o.UpdateSystem {
		if err := UpdateSystemFlags(o.Root, o.Mode == EncryptMode); err != nil {
			return st, err
		}
	}
	return st, nil
}
