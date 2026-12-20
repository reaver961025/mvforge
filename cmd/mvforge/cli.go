// Command mvforge builds enhanced RPG Maker MV/MZ game releases: AVIF image
// conversion with per-folder quality, reference rewriting, unused-asset
// pruning, taurin runtime bundling, webview diagnostics, error logging and
// portable/installer packaging.
package main

import (
	"flag"
	"fmt"
	"os"

	"github.com/reaver961025/mvforge/internal/version"
	"github.com/reaver961025/mvforge/pkg/audioconv"
	"github.com/reaver961025/mvforge/pkg/config"
	"github.com/reaver961025/mvforge/pkg/engine"
	"github.com/reaver961025/mvforge/pkg/rpgmvcrypt"
)

const usage = `mvforge ` + version.Version + ` — releases mejorados de juegos RPG Maker MV y MZ

Uso:
  mvforge build    -project DIR [-config FILE] [-platform linux|windows]
                   [-formats portable,web,sfx,deb,appimage,all] [-out DIR] [-level 0-9]
                   [-variants es,en]  un paquete extra por idioma (loc/<lang>.csv)
  mvforge doctor   -project DIR [-platform linux|windows]
                   diagnostica el proyecto: integridad del núcleo, webview/runtime,
                   tamaños por formato, candidatos a poda, referencias rotas y plugins
  mvforge check    -project DIR     alias de doctor
  mvforge prune    -project DIR     muestra qué se eliminaría (dry-run) con la config actual
  mvforge convert  -project DIR     solo convierte imágenes (en una copia staging)
  mvforge audio    -project DIR [-audio-format F] [-audio-bitrate N]
                   informe del paso de audio (dry-run): purga de duplicados
                   de formato muerto + plan de transcodificación; el build aplica
  mvforge decrypt  -project DIR [-key HEX] [-remove] [-update-system=false]
                   descifra los assets RPG Maker (rpgmvp/rpgmvo/rpgmvm →
                   png/ogg/m4a) con la clave de data/System.json; deja los
                   assets en claro y baja hasEncryptedImages/hasEncryptedAudio
  mvforge encrypt  -project DIR [-key HEX] [-remove] [-update-system=false]
                   cifra los assets planos (png/ogg/m4a) al formato RPG Maker
                   (rpgmvp/rpgmvo/rpgmvm)
  mvforge loc      extract -project DIR [-out FILE]
                   vuelca todo el texto traducible (diálogos, nombres, términos del
                   sistema) a un CSV con IDs estables; re-ejecutar conserva traducciones
  mvforge loc      apply -project DIR -loc FILE [-out DIR]
                   inyecta las traducciones del catálogo en una copia del proyecto
  mvforge patches  list              parches de motor opcionales disponibles (registro)
  mvforge core     check -project DIR
                   versiones declaradas por el core (RPGMAKER_VERSION, pixi)
  mvforge core     upgrade -project DIR -from CORE [-out DIR]
                   trasplanta un core actualizado (RPG-MV-Ace, pixi 5/8) a una copia
  mvforge install  -project DIR     instala el juego directamente en este equipo
  mvforge mcp                       servidor MCP para agentes IA (stdio)
  mvforge mcp-http [-addr :3333]    servidor MCP sobre HTTP streamable
  mvforge tui                       interfaz de terminal interactiva
  mvforge version

Motores soportados (v0.15): RPG Maker MV y RPG Maker MZ (detección
automática por el core del proyecto: js/rpg_core.js vs js/rmmz_core.js).
MZ añade effects/ (Effekseer), fonts/ y movies/ a la auditoría; su audio
es siempre .ogg (sin fallback .m4a) y en web Safari lo decodifica un
vorbisdecoder WASM — por eso en MZ se recomienda vorbis, no opus.

Flags globales (antes del subcomando no hace falta; van después):
  -project   ruta raíz del proyecto RPG Maker (contiene index.html, js/, data/)
  -config    ruta a mvforge.toml (opcional; defaults incorporados)
  -platform  linux (default) | windows
  -formats   lista separada por comas: portable,web,sfx,deb,appimage,all
             web = zip con index.html en la raíz, listo para hosts estáticos (itch.io…)
  -variants  idiomas separados por comas; cada uno busca loc/<lang>.csv junto al
             proyecto y añade artefactos con sufijo -<lang> (build)
  -out       directorio de salida (default ./dist-cli)
  -level     compresión 7z 0..9 (default: la de la config, 9)
  -audio-format  formato final del audio: keep|opus|vorbis|mp3|aac (default: keep)
                 opus/vorbis viajan dentro de .ogg (el motor los pide igual);
                 mp3/aac reescriben AudioManager.audioFileExt a su extensión;
                 en MZ se recomienda vorbis (opus no carga en Safari)
  -audio-bitrate bitrate objetivo kbit/s del audio (0 = default del formato:
                 opus 64, vorbis 80, mp3 96, aac 96)
`

func main() {
	if len(os.Args) < 2 {
		fmt.Fprint(os.Stderr, usage)
		os.Exit(2)
	}
	cmd := os.Args[1]
	args := os.Args[2:]

	switch cmd {
	case "build":
		cmdBuild(args)
	case "doctor", "check":
		cmdDoctor(args)
	case "prune":
		cmdPrune(args)
	case "convert":
		cmdConvert(args)
	case "audio":
		cmdAudio(args)
	case "decrypt":
		cmdCrypt(rpgmvcrypt.DecryptMode, args)
	case "encrypt":
		cmdCrypt(rpgmvcrypt.EncryptMode, args)
	case "loc":
		cmdLoc(args)
	case "patches":
		cmdPatches(args)
	case "core":
		cmdCore(args)
	case "install":
		cmdInstall(args)
	case "version":
		fmt.Println("mvforge " + version.Version)
	case "mcp":
		runMCPServer("stdio", "")
	case "mcp-http":
		addr := ":3333"
		fs := flag.NewFlagSet("mcp-http", flag.ExitOnError)
		fs.StringVar(&addr, "addr", addr, "dirección HTTP")
		fs.Parse(args)
		runMCPServer("http", addr)
	case "tui":
		runTUI()
	default:
		fmt.Fprintf(os.Stderr, "subcomando desconocido: %s\n\n%s", cmd, usage)
		os.Exit(2)
	}
}

type common struct {
	project, cfgPath, platform, formats, out, variants, runtime string
	level, effort                                               int
	preset, cache                                               string
	audioFormat                                                 string
	audioBitrate                                                int
}

func parseCommon(args []string, withFormats, withVariants bool) common {
	fs := flag.NewFlagSet(cmd(), flag.ExitOnError)
	c := common{platform: "linux", formats: "portable", out: "dist-cli", level: -1, effort: -1, cache: ""}
	fs.StringVar(&c.project, "project", "", "ruta del proyecto RPG Maker (MV o MZ)")
	fs.StringVar(&c.cfgPath, "config", "", "ruta a mvforge.toml")
	fs.StringVar(&c.platform, "platform", c.platform, "linux|windows")
	fs.StringVar(&c.runtime, "runtime", "", "wry|cef (wry = WebView del sistema; cef = Chromium embebido, default: config)")
	if withFormats {
		fs.StringVar(&c.formats, "formats", c.formats, "portable,sfx,deb,appimage,all")
	}
	if withVariants {
		fs.StringVar(&c.variants, "variants", "", "idiomas separados por comas (es,en)")
	}
	fs.StringVar(&c.out, "out", c.out, "directorio de salida")
	fs.IntVar(&c.level, "level", c.level, "nivel de compresión 7z (0..9)")
	fs.IntVar(&c.effort, "effort", c.effort, "effort AVIF 0..10 (0 lento/mejor, 10 rápido; default: preset)")
	fs.StringVar(&c.preset, "preset", "", "preset de compresión AVIF: balanced|fast|max (default: balanced)")
	fs.StringVar(&c.cache, "cache", "", "caché de conversiones: on|off (default: on; lo usa build y variants)")
	fs.StringVar(&c.audioFormat, "audio-format", "", "formato final de audio: keep|opus|vorbis|mp3|aac (default: keep)")
	fs.IntVar(&c.audioBitrate, "audio-bitrate", 0, "bitrate objetivo kbit/s del audio final (0 = el del formato)")
	fs.Parse(args)
	return c
}

func cmd() string {
	if len(os.Args) > 1 {
		return os.Args[1]
	}
	return "mvforge"
}

func loadProject(c common) *engine.Project {
	if c.project == "" {
		fatal("falta -project (carpeta raíz del juego RPG Maker MV/MZ)")
	}
	p, err := engine.Detect(c.project)
	if err != nil {
		fatal("%v", err)
	}
	printf("proyecto: %s — %q [%s] (%dx%d)", p.Root, p.Title, p.EngineName, p.Width, p.Height)
	return p
}

func loadCfg(c common) config.Config {
	cfg, err := config.Load(c.cfgPath)
	if err != nil {
		fatal("%v", err)
	}
	if c.level >= 0 && c.level <= 9 {
		switch {
		case c.level == 0:
			cfg.Package.Compression = "store"
		case c.level <= 3:
			cfg.Package.Compression = "fast"
		case c.level <= 5:
			cfg.Package.Compression = "normal"
		default:
			cfg.Package.Compression = "max"
		}
	}
	// control fino de la compresión AVIF: -effort pina el effort numérico,
	// -preset selecciona el perfil; ambos mandan sobre la config (y el
	// effort explícito gana al preset)
	switch c.preset {
	case "":
	case config.PresetBalanced, config.PresetFast, config.PresetMax:
		cfg.Conversions.Preset = c.preset
		cfg.Conversions.Effort = -1 // el preset decide
		cfg.Avif.Effort = config.PresetEffort(c.preset)
	default:
		fatal("preset %q desconocido (usa balanced|fast|max)", c.preset)
	}
	if c.effort >= 0 && c.effort <= 10 {
		cfg.Conversions.Effort = c.effort
		cfg.Avif.Effort = c.effort
	} else if c.effort > 10 || c.effort < -1 {
		fatal("-effort debe ser 0..10 (o -1 = preset)")
	}
	switch c.cache {
	case "":
	case "on", "true":
		cfg.Conversions.Cache = true
	case "off", "false":
		cfg.Conversions.Cache = false
	default:
		fatal("-cache debe ser on|off")
	}
	// control fino del audio final (v0.14): -audio-format pinna [audio]
	// format (misma normalización que la config) y -audio-bitrate el bitrate
	switch c.audioFormat {
	case "":
	case "keep":
		cfg.Audio.Format = ""
	default:
		if _, ok := audioconv.ParseFormat(c.audioFormat); !ok {
			fatal("-audio-format debe ser keep|opus|vorbis|mp3|aac (got %q)", c.audioFormat)
		}
		cfg.Audio.Format = c.audioFormat
	}
	if c.audioBitrate != 0 {
		if c.audioBitrate < 8 || c.audioBitrate > 512 {
			fatal("-audio-bitrate debe ser 8..512 kbit/s (0 = default del formato)")
		}
		cfg.Audio.Bitrate = c.audioBitrate
	}
	return cfg
}

func printf(format string, a ...any) {
	fmt.Printf(format+"\n", a...)
}

func fatal(format string, a ...any) {
	fmt.Fprintf(os.Stderr, "mvforge: "+format+"\n", a...)
	os.Exit(1)
}
