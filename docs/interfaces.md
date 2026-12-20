# Interfaces: TUI, GUI y MCP

Las cuatro interfaces (CLI, TUI, GUI, MCP) ejecutan **el mismo pipeline**
(`pkg/pipeline.Run`) con las mismas opciones; solo cambia la piel. Elige la
tuya:

| Interfaz | Comando | Ideal para |
| --- | --- | --- |
| CLI | `mvforge build …` | Scripts, CI, control fino de flags |
| TUI | `mvforge tui` | Explorar la herramienta desde la terminal |
| GUI | `mvforge-gui` | Uso de escritorio, análisis visual y build con progreso |
| MCP | `mvforge mcp` / `mcp-http` | Agentes IA (Claude, Cursor…) que construyen por ti |

## TUI — `mvforge tui`

Wizard de terminal (bubbletea) en 3 pasos:

1. **Proyecto** — campo de texto con la ruta (prellenado con `.`). Enter
   detecta y valida el proyecto; si falla muestra el error sin salir.
2. **Opciones** — se navega con el teclado:

   | Tecla | Acción |
   | --- | --- |
   | `Tab` / `Shift+Tab` | Cambiar plataforma linux ↔ windows (limpia los formatos que no aplican) |
   | `e` / `E` | Alternar runtime `wry` ↔ `cef` |
   | `←` / `→` | Calidad AVIF de `img/pictures` ±5 (default 75, rango 0-100) |
   | `F` / `f` | Rotar el formato activo |
   | `Espacio` | Activar/desactivar el formato activo |
   | `Enter` | Construir |
   | `Ctrl+C` / `Esc` | Salir |

   Formatos por plataforma: linux → `portable`, `web`, `deb`, `appimage`;
   windows → `portable`, `web`, `sfx`.

3. **Run** — log vivo (`[paso] detalle`, avisos con `[aviso]`), spinner y al
   terminar el resumen: AVIF convertidas (MB antes → después), audio
   convertido, poda, referencias reescritas, parches, core, webview, runtime y
   la lista de artefactos con su tamaño en MB.

La salida va siempre a `dist-cli/`.

## GUI — `mvforge-gui`

Interfaz gráfica (Wails v3.1 + Svelte 5). Al arrancar abre una ventana nativa
que apunta a un servidor local en loopback (`127.0.0.1:puerto`) con la API
HTTP+SSE (`internal/guiapi`) — el mismo frontend y la misma API en modo
ventana nativa y en modo navegador de respaldo (Go puro, sin CGO).

Estructura de la pantalla:

1. **Proyecto** — campo de ruta y botón **Analizar**: chips con título,
   resolución, nº de imágenes y MB, audio, core (versión RPG Maker/pixi, aviso
   si desactualizado), candidatos a poda y MB liberables, y badge del webview
   (con soporte AVIF).
2. **Configuración** — plataforma (linux/windows), runtime (`wry` — WebView
   del sistema / `cef` — Chromium embebido; cef pide la ruta a la distribución
   CEF si no está vendorizada), checkboxes de formatos (los no aplicables a la
   plataforma se desactivan solos: SFX solo Windows, deb/AppImage solo Linux),
   directorio de salida y parches de motor opt-in (`preload`,
   upgrade de core).
3. **Localización** — catálogo CSV de textos → aplicar a una copia del
   proyecto (equivalente a `mvforge loc apply`).
4. **Build** — botón **⚒ Construir release** con barra de progreso en % y
   botón **✕ Cancelar** real; los eventos del pipeline llegan por SSE en vivo.

Compilación (si la necesitas desde fuente):

```sh
go build ./cmd/mvforge-gui                                             # modo navegador
CGO_ENABLED=0 go build -tags "wails,purego,gtk3" -o mvforge-gui-wails ./cmd/mvforge-gui   # wails Linux
CGO_ENABLED=1 GOOS=windows CC=x86_64-w64-mingw32-gcc go build -tags wails -o mvforge-gui.exe ./cmd/mvforge-gui  # cross
```

## MCP — `mvforge mcp`

Servidor MCP (Model Context Protocol) para que agentes IA usen mvforge:

```sh
mvforge mcp                    # stdio (Claude Desktop, Claude Code, Cursor…)
mvforge mcp-http -addr :3333   # HTTP streamable (acceso remoto)
```

Configuración en Claude Desktop (`claude_desktop_config.json`):

```json
{
  "mcpServers": {
    "mvforge": {
      "command": "/ruta/a/mvforge",
      "args": ["mcp"]
    }
  }
}
```

### Tools (9)

| Tool | Qué hace |
| --- | --- |
| `mvforge_version` | Versión del servidor. |
| `mvforge_check_webview` | Diagnóstico del webview del sistema (versión, obsolescencia, AVIF). |
| `mvforge_analyze_project` | Detección del proyecto: título, resolución, tamaño, plugins, core. |
| `mvforge_doctor` | El doctor completo en JSON (núcleo, poda, refs rotas, veredicto). |
| `mvforge_build` | Build completo. Input: `project`, `platform`, `formats` (portable, web, sfx, deb, appimage, all), `out`, `quality` (calidad AVIF por subcarpeta, ej. `{"pictures": 75}`), `engine` (wry/cef), `variants`, `loc_dir`, `patches`, `errlog`. Devuelve artefactos con kind y MB + resúmenes de avif/poda/webview. |
| `mvforge_loc_extract` | Volcar el texto traducible a CSV. |
| `mvforge_loc_apply` | Inyectar traducciones en una copia. |
| `mvforge_decrypt_assets` | Descifrar rpgmvp/rpgmvo/rpgmvm → png/ogg/m4a. |
| `mvforge_encrypt_assets` | Cifrar de vuelta al formato MV. |

### Skills (recursos)

El servidor expone 4 recursos `mvforge://skills/…` que enseñan al agente a
usar la herramienta sin ayuda externa:

- `mvforge://skills/usage` — cómo usar mvforge
- `mvforge://skills/build` — receta completa de build
- `mvforge://skills/config` — configuración TOML y calidad por carpeta
- `mvforge://skills/troubleshooting` — diagnóstico (webview, AVIF, sandbox)

### Flujo típico con un agente

```
Tú:     "analiza /games/mijuego y construye un release web para itch.io"
Agente: mvforge_analyze_project {"path": "/games/mijuego"}
        → título, resolución, tamaño, plugins
        mvforge_build {"project": "/games/mijuego", "formats": ["web"]}
        → artifacts: [{kind: "web", path: "dist-cli/mijuego-web.zip", mb: 12.3}],
          avif_summary, prune_summary, webview_summary
Agente: "Listo: dist-cli/mijuego-web.zip (12.3 MB), súbelo a itch.io como HTML5"
```

Un agente puede además encadenar `mvforge_decrypt_assets` → `mvforge_build`
para un juego cifrado, o `mvforge_loc_extract` → traducción →
`mvforge_loc_apply` → `mvforge_build -variants es`, todo sin salir del
protocolo.

## Arquitectura multi-motor (v0.15)

mvforge ya no está casado con RPG Maker MV. El conocimiento por motor vive
en `pkg/engine` como un **Spec** declarativo que el resto de la herramienta
consume sin importar cuál es:

| Campo del Spec | Qué describe | MV | MZ |
| --- | --- | --- | --- |
| `CoreFiles` | señal de detección | `js/rpg_core.js` | `js/rmmz_core.js` |
| `ImageLoaderPattern` | construcción de URL del ImageManager | `encodeURIComponent(name) + '.png'` | `Utils.encodeURI(name) + ".png"` |
| `AudioFileExtLiterals` | extensiones que `audioFileExt` devuelve | `.ogg` / `.m4a` | `.ogg` |
| `AssetDirs` | carpetas auditadas y enlazadas en staging | `img`, `audio` | + `effects`, `fonts`, `movies` |
| `MetaFn` | origen de título/resolución | `package.json` | `data/System.json` (`advanced.screen*`) |
| `RecommendedAudioFormats` | transcodificaciones seguras | opus, vorbis, mp3, aac | vorbis, mp3, aac (sin opus: el vorbisdecoder WASM de Safari no lo decodifica) |

- `engine.Detect()` prueba los Spec por prioridad (MZ antes que MV: ambos
  comparten `index.html + js/ + data/`) y devuelve el `Project` ligado a su
  motor, con metadatos según el `MetaFn` de cada uno.
- **Añadir un motor nuevo** = escribir un Spec (un archivo en
  `pkg/engine/`) y registrarlo en su `init()`. El pipeline, refrewrite,
  assetaudit, doctor, loc, crypt y las cuatro interfaces lo usan sin
  cambios.
- El resto de mvforge (AVIF, transcodificación de audio, caché de
  conversiones, empaquetado, runtime taurin) es **agnóstico del motor**:
  convertir imágenes o audio para ahorrar espacio es común a varios juegos.
