# Referencia CLI

Obtenla en cualquier momento con `mvforge` (sin subcomando) o `mvforge build -h`.
Flags comunes a casi todos los subcomandos:

| Flag | Default | Significado |
| --- | --- | --- |
| `-project` | — | Ruta raíz del proyecto RPG Maker MV (carpeta con `index.html`, `js/`, `data/`, `img/`; detecta también la variante con `www/`). Obligatorio en casi todo. |
| `-config` | incorporados | Ruta a un `mvforge.toml` opcional. |
| `-platform` | `linux` | `linux` \| `windows` (el build de Windows se puede hacer cross desde Linux). |
| `-runtime` | config (`wry`) | `wry` (WebView del sistema) \| `cef` (Chromium embebido, binarios oficiales CEF vendorizados). |
| `-out` | `dist-cli` | Directorio de salida. |
| `-level` | 9 | Compresión 7z 0..9 (0=store, 1-3=fast, 4-5=normal, 6-9=max). |
| `-preset` | `balanced` | Preset de compresión AVIF: `balanced` \| `fast` \| `max` (balanceado por defecto: buen ratio a velocidad usable). |
| `-effort` | preset | Effort AVIF 0..10 fino (0 lento/mejor, 10 rápido; gana sobre el preset). |
| `-cache` | `on` | Caché de conversiones `on` \| `off`: persiste AVIF **y audio** (opus/vorbis/mp3/aac) junto al juego — nunca dentro del árbol (`<padre-del-root>/.mvforge-cache`; configurable con `[conversions] cache_dir` o la env `MVFORGE_CACHE_DIR`) — para reutilizarlas entre builds y variantes. |
| `-audio-format` | `keep` | Formato final del audio: `keep` \| `opus` \| `vorbis` \| `mp3` \| `aac`. Con `keep` solo se convierten los WAV (a OGG Opus 96k); con un formato, TODO el audio se transcodifica a él y los duplicados por nombre se consolidan. Opus/Vorbis viajan dentro de `.ogg` (el motor los pide igual); mp3/aac reescriben `AudioManager.audioFileExt` a su extensión. |
| `-audio-bitrate` | formato | Bitrate objetivo en kbit/s (Opus es VBR alrededor del valor). Defaults: opus 64, vorbis 80, mp3 96, aac 96. |


## build

```sh
mvforge build -project DIR [-formats portable,web,sfx,deb,appimage,all] \
  [-platform linux|windows] [-runtime wry|cef] [-variants es,en] [-out DIR] [-level 0-9] \
  [-preset balanced|fast|max] [-effort 0-10] [-cache on|off] \
  [-audio-format keep|opus|vorbis|mp3|aac] [-audio-bitrate N]
```

Ejecuta el pipeline completo (ver [artefactos.md](artefactos.md) para la salida).
Con `-variants es,en` se genera además un set de artefactos con sufijo por cada
idioma usando `loc/<lang>.csv` (el paquete base no se toca y cada variante
conserva su propio `install-<lang>.sh`). Las conversiones AVIF/audio se
cachean fuera del árbol del juego (`<padre-del-root>/.mvforge-cache`, v0.14.3): builds repetidos y variantes de
idioma reutilizan las conversiones anteriores (la clave mezcla hash del
archivo + calidad + effort + versión de avifenc, así que cambiar un
parámetro re-codifica y nunca se reusa una conversión con otros ajustes).

## doctor / check

```sh
mvforge doctor -project DIR [-platform linux|windows]
```

**Solo lectura**: nunca modifica el proyecto. Reporta:

- Integridad del núcleo (los 8 archivos del CoreScript; oficial vs RPG-MV-Ace).
- Versión del core (`RPGMAKER_VERSION`, pixi) vía `corecheck`.
- Plugins declarados en `plugins.js` sin archivo correspondiente.
- WebView del sistema (WebKitGTK/WebView2: versión, obsolescencia mín. 2.40, soporte AVIF) y runtime taurin vendorizado.
- Tamaños de `img/` y `audio/` por extensión y auditoría de recursos.
- Candidatos a poda y **referencias rotas** (caras, personajes, parallaxes, títulos, imágenes de eventos, audio).
- Veredicto final: `ok` / `avisos` / `problemas`.

## prune

```sh
mvforge prune -project DIR
```

Dry-run de la poda: lista qué archivos se eliminarían con la configuración
actual (`[prune]` del `mvforge.toml`).

## convert / audio

```sh
mvforge convert -project DIR   # solo imágenes → AVIF (en staging)
mvforge audio   -project DIR   # informe del paso de audio (dry-run)
```

`audio` es un dry-run informativo: muestra qué duplicados de formato muerto
purgaría el build (`.m4a`/`.mp3`/`.wav` que el motor nunca pide), con qué
codificador cuenta (el ffmpeg vendorizado de `third_party/audioconv`
transcodifica desde OGG/M4A/MP3 en ambas plataformas; opusenc solo
WAV/FLAC→Opus) y el plan de transcodificación completo
(`-audio-format`/`-audio-bitrate` aplican igual que en `build`). El proyecto
original no se modifica.

## decrypt / encrypt

```sh
mvforge decrypt -project DIR [-key HEX] [-remove] [-update-system=false]
mvforge encrypt -project DIR [-key HEX] [-remove] [-update-system=false]
```

Convierte los assets del formato cifrado de RPG Maker MV
(`rpgmvp`/`rpgmvo`/`rpgmvm`) a planos (`png`/`ogg`/`m4a`) y al revés, con la
clave `encryptionKey` de `data/System.json` (o `-key`). Algoritmo exacto de MV
1.6.x (cabecera RPGMV de 16 bytes + XOR de los primeros 16 del cuerpo), con
validación de magia antes de escribir y `-update-system` para dejar
`hasEncryptedImages`/`hasEncryptedAudio` coherentes. `decrypt` es el paso previo
natural si tu proyecto viene cifrado y quieres que el build AVIF lo procese.

## loc (localización)

```sh
mvforge loc extract -project DIR [-out FILE]   # volcar texto traducible a CSV
mvforge loc apply   -project DIR -loc FILE [-out DIR]  # inyectar traducciones en una copia
```

El CSV usa IDs estables (JSON-pointer): re-ejecutar `extract` conserva lo ya
traducido. `apply` trabaja sobre una copia. Traduce la columna `translation` en
Excel/Sheets y vuelve a aplicar.

## patches / core

```sh
mvforge patches list                                  # registro de parches disponibles
mvforge core check -project DIR                       # versiones declaradas por el core
mvforge core upgrade -project DIR -from CORE [-out DIR]  # trasplantar core actualizado (RPG-MV-Ace, pixi 5/8) a una copia
```

Parches de motor opt-in del build: `resolution` (resolución correcta: modo stretch del motor, siempre activo) y `preload`
(precarga agresiva) — se activan con `patches.enabled` en el `mvforge.toml` o
desde la GUI/MCP.

## install

```sh
mvforge install -project DIR [-platform ...] [-runtime ...]
```

Instala **el juego** directamente en tu equipo (no mvforge): hace staging del
release y lo copia a `~/.local/opt/<juego>/` con lanzador en `~/.local/bin` y
entrada `.desktop`. Es el equivalente a ejecutar el `install.sh` generado, pero
sin pasar por el 7z.

## mcp / mcp-http / tui / version

```sh
mvforge mcp                     # servidor MCP stdio (agentes IA)
mvforge mcp-http -addr :3333    # servidor MCP HTTP streamable
mvforge tui                     # interfaz de terminal interactiva
mvforge version
```

Ver [interfaces.md](interfaces.md).

## Configuración opcional (`mvforge.toml`)

```toml
[avif]
default_quality = 100
[avif.folders]        # calidad por subcarpeta de img/
pictures = 75

[conversions]         # control fino de la compresión AVIF y el caché
preset = "balanced"   # balanced (default) | fast | max
effort = -1           # -1 = sigue al preset; 0 lento/mejor … 10 rápido
cache = true          # conversiones persistentes entre builds/variants

[audio]
enabled = true        # purga de formatos muertos + WAV→OGG Opus (modo keep)
# format = "keep"     # formato final: keep|opus|vorbis|mp3|aac (todo el
                      # audio se transcodifica a él; opus/vorbis viajan en
                      # .ogg, mp3/aac parchean audioFileExt)
# bitrate = 0         # kbit/s objetivo (0 = default: opus 64, vorbis 80,
                      # mp3/aac 96)
# keep_exts = []       # extensiones conservadas; vacío = auto (.ogg; +.m4a
                      # en builds web por Safari)

[prune]
enabled = true
keep_system_img = true
keep = []             # globs a conservar, p. ej. "img/ui/**"

[package]
compression = "max"   # store|fast|normal|max

[runtime]
engine = "wry"        # wry | cef
# cef_dir = "/ruta/a/cef-dist"   # si usas cef sin la distribución vendorizada
```
