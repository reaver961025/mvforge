# Artefactos del build

## El pipeline (qué ocurre en un build)

Todo `build` pasa por el mismo pipeline sobre una **copia staging** — el
proyecto original jamás se modifica:

1. **Detección** — reconoce la raíz MV (o `www/`), título, resolución, plugins.
2. **(Si aplica) descifrado** — assets rpgmvp/rpgmvo/rpgmvm en claro.
3. **AVIF** — PNG/JPG de `img/` → AVIF con calidad por subcarpeta (default 100,
   `pictures` 75) usando el avifenc vendorizado.
4. **Audio** — purga los duplicados en formatos que el motor nunca pide
   (`.m4a`/`.mp3`/`.wav` referenciados por nombre: el motor pide `.ogg` en
   escritorio) y transcodifica todo el audio al formato final
   (`-audio-format opus|vorbis|mp3|aac`, `-audio-bitrate N`; `keep` mantiene
   el WAV → OGG Opus 96k) con el ffmpeg vendorizado (ambas plataformas;
   trozos `.partNN` reensamblados al caché en el primer uso), el
   opusenc estático vendorizado (solo WAV/FLAC→Opus) o ffmpeg del sistema.
5. **Poda** — imágenes/audio no referenciados (incluido RTP sin usar) fuera del
   release; configurable con `keep` y `keep_system_img`.
6. **Referencias** — el motor se parchea para cargar `.avif`, y los literales
   `"X.png"`→`"X.avif"` / `"X.wav"`→`"X.ogg"` se reescriben en `data/*.json`,
   `js/**` e `index.html`.
7. **Parches opt-in** — `resolution` (resolución correcta: modo stretch del motor, siempre activo), `preload` (precarga
   agresiva), upgrade de core (RPG-MV-Ace, pixi 5/8).
8. **Error log** — inyección de `MVForgeErrorLogger.js`: captura errores JS con
   stacktrace completo y escribe `error.log` junto al ejecutable.
9. **Runtime** — empaqueta taurin (`wry` o `cef`) + libs (Linux incluye
   `libdav1d` y transcodifica AVIF→PNG al vuelo si el WebKitGTK del jugador no
   soporta AVIF).
10. **Empaquetado** — los formatos pedidos, con la compresión máxima.

## Artefactos por formato (`-formats`)

Salida en el directorio `-out` (default `dist-cli/`), con el título saneado
como nombre base (ej. `Test_Quest`):

| Valor | Archivo | Qué es | Plataforma |
| --- | --- | --- | --- |
| `portable` | `Juego.7z` | Release portable: runtime taurin + `www/` + lanzadores `start.sh`/`start.bat`, 7z LZMA2 -mx=9 | linux + windows |
| `web` | `Juego-web.zip` | Zip HTML5 con `index.html` en la raíz: descomprimir en cualquier hosting estático o subir a itch.io | linux + windows |
| `sfx` | `Juego-setup.exe` | Instalador Windows autoextraíble: copia a `%LOCALAPPDATA%`, acceso directo y entrada de desinstalación | windows |
| `deb` | `juego_…_amd64.deb` | Paquete Debian (instala en `/opt` con `.desktop`) | linux |
| `appimage` | `Juego-x86_64.AppImage` | AppImage squashfs-xz (máxima compresión) | linux |
| `all` | — | Todos los anteriores que apliquen a la plataforma | — |

Además, en Linux con formato portable se genera siempre `install.sh` junto al
7z (ver abajo), y con `-variants es,en` se añade un set completo con sufijo por
idioma: `Juego-es.7z`, `Juego-es-web.zip`, `install-es.sh`, … (nunca
sobrescriben los del paquete base).

## Qué recibe el jugador final

| Artefacto | Experiencia del jugador |
| --- | --- |
| `Juego.7z` | Descomprime y ejecuta `start.sh` (Linux) / `start.bat` (Windows) |
| `Juego-web.zip` | Juega en el navegador (itch.io HTML5 o hosting estático) |
| `Juego-setup.exe` | Siguiente-siguiente con shortcut y desinstalador |
| `.deb` / `AppImage` | Instalación nativa del gestor de paquetes / ejecutable universal |
| `install.sh` | Ver abajo |

## `install.sh` (el instalador del juego)

**No confundir**: este `install.sh` lo genera mvforge junto al `.7z` de cada
build Linux (se genera en `pkg/installer`, con el nombre del juego incrustado).
Es para el **jugador final** del juego — no instala mvforge. Uso:

```sh
sh install.sh                 # instala en ~/.local (sin root)
sh install.sh --prefix DIR    # otra raíz, p. ej. sudo sh install.sh --prefix /usr/local
```

Qué hace, paso a paso:

1. **Destino**: crea `$PREFIX/opt/<Juego>/` (default `$HOME/.local/opt/<Juego>/`).
2. **Descomprime** el `<Juego>.7z` que está a su lado en el destino, con el
   primer 7-Zip que encuentre (`7zz`, `7z` o `7za`); si no hay ninguno, aborta
   con un error claro.
3. **Lanzador**: escribe `$PREFIX/bin/<juego>` — script que hace `cd` al
   destino y ejecuta el `taurin` del release (queda en el PATH de `~/.local/bin`).
4. **Entrada de escritorio**: crea `~/.local/share/applications/<juego>.desktop`
   (categoría `Game`) y refresca la base de datos del menú — el juego aparece
   en el lanzador de aplicaciones del escritorio.
5. Imprime cómo ejecutarlo.

Con variantes de idioma cada una lleva su `install-<lang>.sh` apuntando a su
propio `.7z`.

### Alternativa sin distribuir el install.sh

Puedes indicar al jugador que descomprima el `.7z` y ejecute `start.sh`
directamente — el resultado es el mismo; `install.sh` solo añade la comodidad
del PATH y el menú de aplicaciones. También existe `mvforge install -project
DIR` para instalar el juego directamente en tu equipo durante el desarrollo.

## Tamaños esperados

La reducción viene de la suma de: AVIF (img −79% medido en Claire's Quest),
poda (−658 MB de RTP de audio sin usar en ese mismo juego, más los
duplicados `.m4a`/`.mp3`/`.wav` que el motor nunca carga), el audio final
(Opus 64k por defecto, configurable) y compresión LZMA2/squashfs-xz. La contrapartida: los builds tardan (la
conversión AVIF con effort alto es CPU-intensiva); usa `-preset fast`
para iterar rápido y guarda el `max` para el release

Además, desde v0.12 los builds repetidos y las variantes de idioma no
re-codifican nada: las conversiones AVIF/Opus se cachean en
`<padre-del-root>/.mvforge-cache` — v0.14.3: fuera del árbol del juego para que ninguna copia al release pueda arrastrarlo — (clave = hash del archivo + calidad + effort +
versión de avifenc) y el caché se reutiliza entre builds. Solo el primer
build paga el coste de codificar.
final.
