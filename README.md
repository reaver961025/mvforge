# mvforge

**Builds de releases mejorados para juegos RPG Maker MV** — una sola herramienta
que convierte los gráficos a AVIF y el audio a un formato final configurable
(Opus/Vorbis/MP3/AAC con bitrate a elección), reescribe todas las
referencias, poda los recursos sin usar, cambia el runtime de NW.js a **taurin**
(Rust/Tauri), diagnostica el proyecto antes de construir y empaqueta todo (incluido
un **zip web HTML5** para hosts estáticos/itch.io) con la máxima compresión.

## Instalación (desde un release de GitHub)

Cada release trae **todo incluido** (binarios + `third_party/` con CEF
precompilado, 7zz, avifenc, opusenc, runtimes taurin wry/cef, AppImage y
squashfs): no hay descargas ni compilaciones posteriores.

**Linux** (glibc ≤ 2.34, Ubuntu 22.04+):

```sh
curl -LO https://github.com/reaver961025/mvforge/releases/download/v0.12.2-linux/mvforge-v0.12.2-linux-amd64.zip
mkdir -p ~/apps && unzip mvforge-v0.12.2-linux-amd64.zip -d ~/apps/
chmod +x ~/apps/mvforge/mvforge ~/apps/mvforge/mvforge-gui
# opcional: enlazar al PATH
sudo ln -s ~/apps/mvforge/mvforge /usr/local/bin/mvforge
sudo ln -s ~/apps/mvforge/mvforge-gui /usr/local/bin/mvforge-gui
# verificar que encuentra los binarios vendorizados
mvforge doctor -project /ruta/al/juego
```

**Windows**: descomprimir `mvforge-v0.12.2-windows-amd64.zip` donde quieras y
ejecutar `mvforge.exe` / `mvforge-gui.exe`. Sin instalación ni permisos.

Importante:

- **Mantén la estructura del zip** (`mvforge` junto a `third_party/`): el
  binario busca `third_party/` en `./third_party`, junto al ejecutable y hasta
  dos directorios arriba, o en la ruta de la variable `MVFORGE_THIRD_PARTY`.
- El `install.sh` que genera cada build (junto al `.7z` Linux) es para el
  **jugador final** del juego, no para instalar mvforge — ver
  [docs/guias-de-uso.md](docs/guias-de-uso.md).

## Nota: estructura de los releases (obligatoria)

> **Todo release de mvforge es un zip autocontenido por plataforma.** No se
> publican binarios sueltos: la CI compila `dist/`, pero el asset del release
> es el paquete completo, listo para "descomprimir y usar".
>
> Estructura del zip (Linux: `pkg-linux/`, Windows: `pkg-windows/`):
>
> ```text
> pkg-linux/
> ├── mvforge            # CLI (flags CI: -trimpath -ldflags "-s -w")
> ├── mvforge-gui        # GUI
> ├── README.md
> ├── LICENSE
> └── third_party/       # COMPLETO, tal cual el repo
>     ├── 7zz/  appimage/  avifenc/  squashfs/  sfx/
>     ├── cef/packages/       # CEF precompilado (partes ≤90 MB + SHA256SUMS)
>     ├── taurin-bin/{linux,windows}/   # runtimes wry (taurin) + cef
>     └── audioconv/          # opusenc + partes ffmpeg (.partNN + SHA256SUMS)
> ```
>
> Reglas:
>
> 1. **Nombre**: `mvforge-v<versión>-linux-amd64.zip` /
>    `mvforge-v<versión>-windows-amd64.zip` (tag `v<versión>`).
> 2. **Binarios compilados desde el commit exacto del tag**, con
>    `internal/version` estampado al número del release.
> 3. **`third_party/` completo del tag** — incluidas las partes de ffmpeg del
>    host (`.partNN`, sin las del otro SO) y los paquetes CEF: el zip debe
>    funcionar sin red ni compilaciones (audio OGG/M4A/MP3 incluido; ffmpeg se
>    re-ensambla al caché del usuario en el primer uso).
> 4. **Runtime taurin con `aspect_keeper`**: desde v0.16.3 el binario
>    vendorizado de `third_party/taurin-bin/` es el build con ventana
>    redimensionable y proporción anclada (v0.15.0). Ese es el runtime
>    oficial de aquí en adelante — un release nunca debe vendorizar un
>    taurin anterior (ventana fija). Verificación rápida:
>    `strings taurin | grep 'taurin:aspect'`.
> 5. **Notas del release**: instrucciones de uso (unzip + chmod + doctor) y
>    tabla **SHA-256** de cada asset (como v0.12.3).
>
> Ensamblado reproducible: `scripts/make_release_zip.sh <versión>` desde un
> checkout del tag. Tamaño esperado: ~430 MB por plataforma (CEF optimizado
> ~311 MB + ffmpeg ~137 MB en partes + herramientas).

## Inicio rápido

```sh
# 1. Diagnóstico del proyecto (solo lectura: núcleo, webview, poda, refs rotas)
mvforge doctor -project /ruta/al/juego
# 2. Release Linux completo
mvforge build -project /ruta/al/juego -formats portable,web,deb,appimage
# 3. Release Windows (desde Linux, cross)
mvforge build -project /ruta/al/juego -platform windows -formats portable,sfx,web -out dist-win
```

Salida en `dist-cli/`: `Juego.7z` (portable), `Juego-web.zip` (HTML5 para
itch.io), `Juego-setup.exe` (instalador SFX), `.deb`, `AppImage` e `install.sh`.
El proyecto original nunca se modifica (todo ocurre en un staging temporal).

Las cuatro interfaces (CLI, `mvforge tui`, `mvforge-gui`, `mvforge mcp`) ejecutan
el mismo pipeline. Guía completa con flujos y resultado esperado:
**[docs/guias-de-uso.md](docs/guias-de-uso.md)** · instalación detallada:
[docs/instalacion.md](docs/instalacion.md) · referencia CLI:
[docs/cli.md](docs/cli.md) · interfaces TUI/GUI/MCP:
[docs/interfaces.md](docs/interfaces.md) · artefactos del build:
[docs/artefactos.md](docs/artefactos.md) · wiki completa: [wiki/](wiki/).

Novedades v0.16.0: **cero imágenes rotas en juegos cifrados y traducidos** —
(1) la poda entiende las composiciones con secuencias de control RPG Maker
(`ero_syu_\V[181]` → conserva `ero_syu_0/1/2.png`), (2) nuevo paso *casefix*:
alias de mayúsculas para los nombres que el runtime compone y Windows
resolvía por NTFS pero Linux (ext4) no (`"actor_"+id` contra `Actor_1.png`,
el comando traducido `Load` contra `load.png` — 42 aliases en el juego de
prueba), (3) descifrado automático en staging de proyectos con extensiones
`.png_`/`.ogg_`/`.m4a_` (Translator++) además de rpgmvp/rpgmvo/rpgmvm, con
paso-through de falsos cifrados, (4) flag `-work` para el staging y limpieza
segura del directorio compartido.

Novedades v0.11.1: **16 bugfixes** (launchers rotos con cef, variantes que se
sobrescribían, install.sh roto, MCP sin variants, fuga de staging en /tmp).

Novedades v0.11.0: **taurin-cef real para Linux y Windows — Chromium embebido sin compilar nada, lanzadores oficiales**.
- **`-runtime cef` funciona de verdad en ambas plataformas**: los lanzadores
  son los binarios **oficiales precompilados del proyecto CEF** (canal stable,
  CEF 158.0.7+g8900448 / Chromium 158.0.8127.108): `cefsimple` (linux, 2.7 MB)
  y `cefclient` (windows, 4.6 MB), vendorizados como
  `third_party/taurin-bin/<plat>/taurin-cef[.exe]` — **ya vienen dentro del
  repo y dentro de cada release de GitHub**, listos para usar sin compilar
  ni descargar nada.
  (Los antiguos `build_taurin_cef_*.sh` dependían de una feature
  `runtime-cef` que no existe en upstream; se eliminaron.)
- Verificado con sonda bajo Xvfb contra el layout real del release:
  el lanzador generado carga el juego con la URL absoluta en runtime
  (`--url="file://$PWD/www/index.html"` — en una URL file:// la ruta debe
  ser absoluta, tres barras; `file://www/…` significaría "host www" y
  Chromium la rechaza con ERR_INVALID_URL), el XHR a `data/*.json`
  funciona con `--allow-universal-access-from-files` (el patrón MV), AVIF
  se decodifica nativo (Chromium) y `localStorage` persiste entre
  ejecuciones (guardados OK).
- **Binarios de terceros completos para Windows**: `7zz.exe` (7-Zip 25.01
  standalone x64) y `avifenc.exe`/`avifdec.exe` (libavif 1.4.2 estático
  oficial) vendorizados — un build de Windows ya no depende de binarios
  del sistema.
- **Bugfixes**: el zip web se crea con ruta absoluta (antes, con `-out`
  relativo quedaba dentro del staging); la GUI ya no cancela el build al
  responder el POST (contexto propio del job + botón *Cancelar* real);
  badge WebView de la GUI lee `avif_supported` (antes `avif_native`,
  siempre falso); `mvforge install` respeta `-runtime`; doctor honesto
  sobre cef; lanzadores start.sh/start.bat pasan los switches CEF; el
  pipeline ya no deja staging basura en /tmp (nuevo
  `pipeline.CleanupStaging`).
- **Paridad de interfaces**: MCP añade `mvforge_doctor`,
  `mvforge_loc_extract`, `mvforge_loc_apply` y `engine` en `mvforge_build`;
  TUI con runtime wry/cef, formatos por plataforma y log vivo; GUI con
  versión, cancelar y explicación honesta de cef.
- **Reorganización**: `internal/version` unifica la versión (CLI/MCP/GUI);
  `third_party/taurin/README-mvforge.md` documenta el diff exacto contra
  upstream; `third_party/taurin-bin/README.md` la procedencia de cada
  binario; LICENSE (MIT) y CI (`ci.yml`) nuevos.

Novedades v0.10.0: **cifrado RPG Maker MV — decrypt/encrypt de assets rpgmvp/rpgmvo/rpgmvm**.
- `mvforge decrypt -project DIR` y `mvforge encrypt -project DIR` convierten
  en sitio los assets del formato MV (rpgmvp/rpgmvo/rpgmvm) a planos
  (png/ogg/m4a) y al revés, con la clave `encryptionKey` de `data/System.json`
  (o `-key`): el algoritmo exacto de `Decrypter.decryptArrayBuffer` (MV 1.6.x)
  — cabecera RPGMV de 16 bytes y XOR de los primeros 16 bytes del cuerpo.
- Validación de magia PNG/OGG/M4A antes de escribir (no encripta basura y
  detecta una clave incorrecta al descifrar), `-remove` para borrar los
  originales y `-update-system` para dejar `hasEncryptedImages` /
  `hasEncryptedAudio` coherentes con el resultado.
- Las mismas operaciones expuestas al MCP: `mvforge_decrypt_assets` y
  `mvforge_encrypt_assets` — un agente IA puede descifrar un juego cifrado y
  encadenar el build AVIF sin salir del protocolo.
- Verificado contra un juego MV real: 1250/1250 assets descifrados (832
  rpgmvp + 418 rpgmvo, magia correcta al 100%) y round-trip byte a byte.

Novedades v0.12.0: **CEF optimizado y flujo de conversión con caché**.
- **Cambio 1 — CEF vendorizado optimizado en ambas plataformas**: el script
  de vendorización (`make_cef_packages.sh`) ahora aplica `strip
  --strip-unneeded` a **todos** los binarios del bundle (por magia de
  archivo: ELF y PE — `libcef.so`, `libvk_swiftshader.so`, `libvulkan.so.1`,
  `chrome-sandbox`, `libcef.dll`, `vk_swiftshader.dll`, `d3dcompiler_47.dll`,
  `dxcompiler.dll`, `vulkan-1.dll`, `bootstrap.exe`…), elimina el contenido
  dev-only que nunca entra en un release (`include/`, `libcef_dll/`, `cmake/`,
  `bazel/`, `*.lib`, `CREDITS.html`) y re-empaqueta de forma determinista.
  Los paquetes vendorizados pasan de **497 MB → 311 MB**. Los lanzadores
  taurin también van stripped (`taurin` 16→12 MB, `taurin-cef` 2.6 MB→772 KB).
  Verificado: exportaciones dinámicas intactas (247 `libcef.so` / 254
  `libcef.dll` / 30 `chrome_elf.dll`), dav1d/AVIF presente, glibc ≤ 2.25,
  `chrome-sandbox` ejecutable, y `taurin-cef` arranca con el bundle (carga
  ICU/pak). El caché del usuario se re-extrae automáticamente cuando el
  contenido vendorizado cambia (marker con sha256 del tarball). Flags del
  script: `--keep-sdk` (conservar headers/cmake para compilar contra CEF),
  `--keep-credits`, `--locales "es,en"` (filtrar idiomas).
- **Cambio 2 — las conversiones AVIF/OGG ya no se pierden**: caché
  persistente de conversiones en `<proyecto>/.mvforge-cache` (on por
  defecto). La clave mezcla hash del archivo + calidad + effort + versión de
  avifenc/opusenc, así que **cambiar un parámetro re-codifica** (nunca se
  reusa una conversión con otros ajustes) y los builds repetidos, las
  variantes de idioma (`-variants es,en`) y los formatos de distribución
  reutilizan todas las conversiones anteriores — solo el primer build paga
  la codificación (medido: 2.º build y variante completa con 100% de hits,
  conversión ~10 ms frente a ~30 s).
- **Cambio 2 — control fino de la compresión AVIF**: nueva sección
  `[conversions]` en `mvforge.toml` con `preset = "balanced" (default) |
  "fast" | "max"` y `effort = -1..10` (el explícito gana al preset), además
  de los flags CLI `-preset`, `-effort` y `-cache on|off`. El default
  **balanceado** (effort 5) da buen ratio a velocidad usable; `max` (2)
  apura el tamaño a costa de tiempo y `fast` (8) para iterar.

Novedades v0.9.0: **CEF vendorizado — Chromium embebido sin compilar nada**.
- La distribución binaria oficial de CEF (canal stable) va vendorizada en
  `third_party/cef/packages` para Linux y Windows: **CEF 158.0.7 con
  Chromium 158.0.8127.108**, la estable más moderna. Los tarballs oficiales
  superan el límite de 100 MB por archivo de GitHub, así que se versionan
  partidos en trozos de 90 MB con su `SHA256SUMS`
  (`scripts/make_cef_packages.sh`).
- `mvforge build -runtime cef` ya **no exige `[runtime] cef_dir`**: si no se
  configura, reensambla y extrae los paquetes vendorizados en streaming
  (Go puro: `compress/bzip2` + `archive/tar`, sin herramientas externas,
  con verificación SHA-256) al caché del usuario y usa esa distribución.
  El release del juego recibe `Release/` + `Resources/` fusionados junto al
  lanzador — el juego lleva **su propio Chromium**, sin depender del WebView
  del sistema ni de descargas.
- **Linux compatible con Ubuntu 22.04**: `libcef.so` enlaza como máximo
  contra **glibc 2.25** (verificado con `objdump -T`), muy por debajo del
  glibc 2.35 de jammy. **AVIF incluido en ambos**: el decodificador dav1d
  (`image/avif`) va de serie en libcef.so y libcef.dll — el transcodificador
  AVIF del pipeline y el del Chromium del runtime quedan cubiertos.
- El layout acepta dos formas: el bundle plano histórico (`icudtl.dat`,
  `libcef.*`, `*.pak` junto al ejecutable) y el layout oficial de la
  distribución (`Release/` + `Resources/`); `mvforge doctor` muestra el
  estado de la distribución vendorizada. Más detalles en
  `third_party/cef/README.md`.

Novedades v0.8.1:
- **fix crítico del parche errlog**: el bootstrap de errores se inyectaba en
  `index.html` como JS crudo **sin `<script>`** y el navegador lo pintaba
  como texto plano (la pantalla quedaba en texto). Ahora va envuelto en
  `<script>…</script>` y hay test de regresión. Detectado abriendo un
  release real en Xvfb.
- **packager con hardlinks** staging→release (mismo filesystem): los
  releases de juegos grandes necesitan la mitad de espacio y tiempo.
- runtime windows `taurin.exe` vendored de nuevo en `third_party/taurin-bin/windows/`
  (los releases del CLI de Windows ya empaquetan runtime).

Novedades v0.8.0: **elección del runtime de escritorio** (Tauri 3.0 ya trae
dos runtimes listos):
- **wry** (default): el WebView del sistema — WebView2 (Windows),
  WKWebView (macOS), WebKitGTK (Linux). Es el `taurin` de siempre, con
  libdav1d para el fallback AVIF.
- **cef**: el release lleva **su propio Chromium** (distribución oficial CEF
  precompilada; desde v0.11.0 el lanzador también es oficial: cefsimple/
  cefclient). La distribución se aporta con `[runtime] cef_dir`
  (`icudtl.dat`, `libcef.so/libcef.dll`, `chrome_elf.dll`, `*.pak`, `locales/…`)
  o, si no, con la vendorizada en el repo (ver v0.9.0). mvforge **valida el
  bundle** (lista los archivos que faltan) y lo instala junto al lanzador.
  Elegir cef sin binario/bundle es un **error claro**, nunca un fallback
  silencioso a wry. Desde v0.12.3 el release pre-sembrado
  `userdata/Local State` (`cefclient.window_restore`) abre la ventana del
  juego con la resolución de `package.json` en Windows (cefclient) — los
  lanzadores oficiales de CEF miden 800x600 fijos y no aceptan ningún
  switch de tamaño; el flag `--cache-path` apunta a ese `userdata/` (que
  además persiste el localStorage del juego). En Linux (cefsimple, sin
  ventana restaurable) el parche `resolution` (siempre activo) escala el
  juego dentro de la ventana con el modo stretch del propio motor.
- CLI: `mvforge build -runtime wry|cef`; GUI: selector "Runtime de
  escritorio" + campo de distribución CEF; doctor: muestra ambos flavors
  (`wry: …; cef: …`); el resumen TUI/GUI reporta el engine del release.

Novedades v0.7.0: **detección y actualización del core del motor** — si el
proyecto usa un core modernizado (RPG-MV-Ace con Pixi v8/WebGPU, rebuilds de
pixi 5.3, …) o quieres subirlo, mvforge ya lo maneja:
- **`mvforge core check`** (y el doctor/GUI): lee las versiones que el core
  declara (`Utils.RPGMAKER_VERSION` y la versión embebida en pixi.js) y marca
  `core actualizado` cuando pixi es ≥ 5.
- **`mvforge core upgrade`**: trasplanta el core actualizado a una **copia**
  del proyecto; reescribe la lista de scripts del `index.html` (retira los
  viejos, inserta los nuevos) y solo toca scripts de motor — `plugins.js` y
  `main.js` se conservan. El trasplante es atómico (si falta un archivo de la
  fuente, no se toca nada) e idempotente.
- **build**: `[core] upgrade_dir = "ruta/al/core"` (o el campo de la GUI)
  aplica el trasplante sobre la copia staging antes del resto de pasos; el
  resumen TUI/GUI lo muestra (`core 4.5.6 → pixi 8.0.4 (N archivos)`).

Novedades v0.6.0: la GUI y la TUI alcanzan la paridad con el CLI.
- **GUI**: sección «Parches de motor» (resolution / preload / errlog) en la
  configuración del build y sección «Localización» que simula (dry-run) o
  aplica un catálogo CSV sobre una copia del proyecto vía `POST /api/loc`;
  el resumen muestra los parches aplicados (`id:versión`).
- **TUI**: el resumen final lista los parches aplicados.
- **Windows con audio**: el release de Windows vendoriza el `opusenc.exe`
  oficial (opus-tools 0.2 + libopus 1.3, BSD), así que quienes ejecutan
  mvforge en Windows también convierten WAV→Opus. El paquete Linux deja de
  arrastrar los `.exe`.

Novedades v0.5.0: **registro de parches de motor opcionales** (propuesta E del
roadmap) — la inyección del logger de errores se generaliza en un registro de
parches versionados y **opt-in** (`mvforge patches list`). Se estrenan dos:
- **`resolution`** (escalado dinámico de resolución): canvas nítido
  (nearest-neighbor) y letterbox que respeta el aspecto lógico. Solo CSS: no
  anula funciones del motor, así que no rompe plugins heredados.
- **`preload`** (precarga agresiva): genera `img/mvforge_manifest.json` con las
  imágenes que sobreviven a la poda (png/jpg/avif, nombres lógicos) y precarga
  los bitmaps en segundo plano de uno en uno para eliminar tirones.
- **`errlog`** sigue siendo un parche más (v1.1.0), activo por defecto vía
  `[error_log] enabled`; actívalos con `[patches] enabled = ["resolution",
  "preload"]` en mvforge.toml.

Novedades v0.4.0: **localización en tiempo de build** (propuesta D del roadmap,
inspirada en rpg_locale) — `mvforge loc extract` vuelca todo el texto traducible
(diálogos, opciones, nombres, mensajes del sistema) a un **CSV con IDs estables**;
`mvforge loc apply` inyecta las traducciones en una copia del proyecto; y
`mvforge build -variants es,en` genera un paquete por idioma además del base.
Los comentarios de eventos, llamadas a script y notas de plugins **no** se
extraen (traducirlos rompería el juego); la opción de condición (402) se
sincroniza sola con su opción (102) al re-extraer.

Novedades v0.14.4: **carpetas de carga dinámica en la poda + rutas
normalizadas por plataforma destino**. Dos correcciones motivadas por el
release Linux de Claire's Quest que moría con «Failed to load:
img/ui/Portraits/Defiance_Default.avif» al abrir el menú con Escape:

- **Poda: conservación de carpetas cargadas con nombres compuestos.** Los
  plugins legacy pasan un literal de carpeta al cargador y componen el
  nombre del archivo en runtime (`ImageManager.loadBitmap('img/ui/Portraits/',
  mood + '_' + outfit)`); el nombre compuesto nunca aparece en el corpus de
  referencias y la poda eliminaba los 90 retratos de atuendo del juego. La
  auditoría ahora detecta esas carpetas (literal de carpeta alimentando el
  cargador, o literal de carpeta concatenado con una expresión — con `/` o
  con `\`) y las conserva enteras; las carpetas estándar del motor
  (`img/pictures`, `img/faces`, …) quedan excluidas porque sus nombres viven
  en `data/*.json` y el prefijo dinámico de nombres ya las cubre. El
  resumen del build y `mvforge doctor` muestran qué carpetas se conservaron
  por esta regla y cuántos archivos salvó.
- **Parche `winpaths` (always-on): separadores según la plataforma del
  release.** Los plugins escritos solo para NW.js/Windows construyen rutas
  con `\` (`path.join(base, 'img\\ui\\Portraits\\' + file)`), pero el FS
  virtual de los runtimes mvforge (wry/cef) usa `/` en TODAS las
  plataformas: la comprobación `StorageManager.checkFileExistence` fallaba
  siempre fuera de Windows y el menú caía al atuendo por defecto. El parche
  inyectado en `<head>` envuelve `require('fs')`/`require('path')` y
  normaliza los separadores de las rutas de entrada (nunca los datos
  guardados); `node_compat.js` de taurin también lo hace de origen para
  futuras recompilaciones del runtime. `mvforge doctor` lista los archivos
  JS que dependen del parche.

Novedades v0.14.3: **caché de audio con hits reales + releases sin caché ni
basura del proyecto**. Dos correcciones motivadas por el release de Claire's
Quest publicado con 88 MB de caché AVIF dentro de `www/` y un `README.md`/
`package.json`/`.gitignore` ajenos al juego:

- **La caché de conversiones (AVIF **y audio**) ya no vive dentro del árbol
  del juego.** Ahora se abre en `<padre-del-root>/.mvforge-cache` — si el
  proyecto se detecta como `<repo>/www`, el caché acaba en
  `<repo>/.mvforge-cache`, jamás junto a `index.html` — y se puede fijar con
  `[conversions] cache_dir` (relativo → al root del juego) o la env
  `MVFORGE_CACHE_DIR`. El caché de **audio** (opus/vorbis/mp3/aac, clave =
  hash del origen + formato + bitrate + versión del codificador) ya existía
  desde v0.14.0 y ahora comparte la misma política de ubicación.
- **Filtro de release `pkg/relfilter`**: las DOS copias del pipeline
  (proyecto→staging y staging→release) y además los switches `-xr!` del 7z
  excluyen todo lo que no pertenece a un juego RPG Maker MV, aunque el
  proyecto de entrada lo lleve: la caché `.mvforge-cache`, **cualquier
  dotfile/dotdir** (`.git`, `.gitignore`, `.DS_Store`…), **markdown**
  (`README.md`, `CHANGELOG.markdown`), manifiestos de Node (`package.json`,
  lockfiles, `node_modules`), ficheros del editor (`*.rpgproject`,
  `*.rvdata2`), basura del SO (`Thumbs.db`, `desktop.ini`) y backups
  (`*.bak`, `*~`). El motor solo consume `index.html` + `js/ data/ img/
  audio/ fonts/ icon/ movies/ effects/ save/` — el release queda exactamente
  con eso (más el runtime taurin y los lanzadores que genera mvforge).

Novedades v0.15.0: **ventana del juego redimensionable con proporción
anclada + un único error.log**. Dos correcciones centradas en el runtime
taurin (wry):

- **Ventana redimensionable con el aspect ratio del juego.** La ventana ya
  no es fija: se puede redimensionar libremente, tiene botón de maximizar
  y el ratio se mantiene anclado al del juego. En Linux el anclaje es
  nativo (geometry hint GDK de GTK: el WM aplica la proporción durante el
  propio arrastre, sin parpadeo); en Windows se corrige al soltar el
  arrastre (tao no expone `WM_SIZING`). El tamaño inicial ya no es
  800x600 fijo: se toma la resolución nativa del juego (`package.json`
  window o `data/System.json` screenWidth/screenHeight — juegos MZ sin
  package.json abrían en miniatura) y se recorta al área de trabajo del
  monitor si no cabe (un juego 1920x1080 abre completo y visible en un
  portátil 1366x768). Al maximizar, la ventana llena la pantalla y el
  motor dibuja el letterbox (modo stretch); restaurar vuelve al ratio.
  Límites sanos: mínimo 320x240, máximo 8K.
- **Un solo error.log, junto al ejecutable.** El plugin
  MVForgeErrorLogger escribía DOS registros: `error.log` junto al
  ejecutable (comando `mvforge_error_log`) y `www/error.log` (rama NW.js
  `fs.appendFileSync` junto a `index.html`). La rama NW.js se elimina:
  queda una única ruta, la de fuera de `www/`, al nivel del binario taurin.
- **Sin falsos fallos de imagen `.png` en el log.** Los errores
  «Bitmap: fallo al cargar imagen: …png» en juegos convertidos a AVIF eran
  ruido: el protocolo `rpgmv://` resuelve `X.png` leyendo el gemelo `X.avif`
  cuando el `.png` no existe, pero el 404 intermedio disparaba el hook de
  `Bitmap._onError` aunque el gráfico acabara cargando (el motor lo recupera
  con retry o `ThroughFailedToLoad`). Ahora el hook re-verifica con un HEAD
  al gemelo `.avif` antes de registrar: si existe, reintenta la carga y no
  contamina el log. Los fallos reales se siguen registrando igual.

Novedades v0.14.2: **taurin Linux recompilado contra glibc ≤ 2.34** — el
binario anterior exigía `GLIBC_2.38`/`2.39` y no arrancaba en Ubuntu 22.04.
Rebuild con sysroot jammy en espacio de usuario (`scripts/rebuild_jammy.py`,
sin root): `objdump -T` verifica max `GLIBC_2.34` (taurin) y `GLIBC_2.34`
(libdav1d.so.7); prueba end-to-end dentro del userland jammy. Ver sección
[Compatibilidad glibc](#compatibilidad-glibc-del-runtime-linux-wry).

Novedades v0.14: **purga completa de formatos de audio + audio final
configurable**. RPG Maker MV referencia el audio por *nombre sin extensión* y
añade la extensión en runtime (`audioFileExt`: `.ogg` en escritorio, `.m4a`
cuando el webview no soporta OGG): los `.m4a`/`.mp3`/`.wav` referenciados por
nombre que sobrevivían a la poda clásica son peso muerto — el motor nunca los
pide. mvforge ahora los purga (avisando de los que dejan el juego en silencio),
además de transcodificar todo el audio al **formato final** elegido con
`-audio-format opus|vorbis|mp3|aac` y `-audio-bitrate N` (defaults: opus 64k,
vorbis 80k, mp3/aac 96k), consolidando los duplicados por nombre en un único
fichero y parcheando `AudioManager.audioFileExt` cuando el formato final no
viaja en `.ogg`.

Novedades v0.3.1: **codificador de audio vendorizado** — `opusenc` estático
(opus-tools 0.2 + libopus 1.5.2, licencias BSD, sin glibc dinámica) en
`third_party/audioconv/`, listo para convertir WAV sin depender del sistema.

Novedades v0.3.0 (inspirado en el proyecto comunitario
[RPG-MV-Ace](https://github.com/RyanBram/RPG-MV-Ace)):
- **Formato web** (`-formats web`): zip con `index.html` en la raíz, listo para
  descomprimir en cualquier hosting estático o subir a itch.io como juego HTML5.
- **Audio**: paso `audioconv` (WAV → OGG Opus 96k) + reescritura de literales
  `.wav` → `.ogg` en plugins y datos.
- **`mvforge doctor`**: diagnóstico pre-build (núcleo, webview/runtime, tamaños,
  candidatos a poda, referencias rotas, plugins sin archivo, veredicto).
- **Compatibilidad RPG-MV-Ace**: doctor identifica el CoreScript comunitario
  (Pixi v7) y la suite de tests verifica el pipeline completo sobre él.

```
mvforge build -project /ruta/al/juego -platform linux -formats portable,web,deb,appimage
```

## Localización multiidioma

```bash
# 1) volcar el texto traducible (re-ejecutar conserva lo ya traducido)
mvforge loc extract -project /ruta/al/juego          # → loc/mvforge-textos.csv

# 2) traducir la columna "translation" (Excel/Sheets; IDs estables por JSON-pointer)

# 3) aplicar a una copia del proyecto
mvforge loc apply -project /ruta/al/juego -loc loc/es.csv   # → /ruta/al/juego-loc

# 4) o generar un paquete por idioma además del base
mvforge build -project /ruta/al/juego -formats web,portable -variants es,en
#    → Juego-portable.7z, Juego-web.zip (base) + Juego-es-*, Juego-en-*
```

## Runtime: wry o cef

```bash
mvforge build -project /ruta/al/juego                     # wry (default)
mvforge build -project /ruta/al/juego -runtime cef        # Chromium embebido
# mvforge.toml:
#   [runtime]
#   engine = "cef"
#   cef_dir = "/ruta/a/cef-dist"   # icudtl.dat, libcef.*, *.pak, locales/
```

El binario cef se compila con `scripts/build_taurin_cef_linux.sh` /
`build_taurin_cef_windows.sh` (misma cadena de herramientas que el wry,
feature `runtime-cef` de Tauri 3.0). Con cef el AVIF lo decodifica el propio
Chromium; con wry sigue funcionando el fallback dav1d de taurin.

## Core del motor actualizado

```bash
mvforge core check -project /ruta/al/juego
mvforge core upgrade -project /ruta/al/juego -from /ruta/a/RPG-MV-Ace   # copia <proyecto>-core
mvforge build -project …   # con [core] upgrade_dir = "/ruta/a/RPG-MV-Ace" en mvforge.toml
```

Solo se mueven `js/rpg_*.js` y `js/libs/*.js`; la detección es genérica
(pixi 4 stock, rebuilds 5.x, migraciones v8) y compatible con los parches
de mvforge (resolution/preload no anulan funciones del motor).

## Cifrado RPG Maker MV (rpgmvp/rpgmvo/rpgmvm)

```bash
mvforge decrypt -project /ruta/al/juego -remove   # rpgmvp/rpgmvo/rpgmvm → png/ogg/m4a
mvforge encrypt -project /ruta/al/juego -remove   # png/ogg/m4a → rpgmvp/rpgmvo/rpgmvm
mvforge decrypt -project … -key d41d8cd9…        # clave manual (si no, data/System.json)
```

Implementa el algoritmo exacto de `Decrypter.decryptArrayBuffer` (MV 1.6.x):
cabecera RPGMV de 16 bytes y los primeros 16 bytes del cuerpo XOR la clave de
`encryptionKey` (System.json); el resto va en claro. La clave se lee del
propio proyecto, valida la magia PNG/OGG/M4A antes de tocar nada, y
`-update-system` (default on) deja `hasEncryptedImages/hasEncryptedAudio`
coherentes para que el motor cargue los archivos resultantes. Los mismos
pasos están disponibles vía MCP como `mvforge_decrypt_assets` y
`mvforge_encrypt_assets`. Un flujo típico para un juego cifrado: `decrypt`
→ `build` (AVIF + poda + 7z) — el descifrado deja los assets listos para la
conversión y las referencias del motor se reescriben igual que en un juego
sin cifrar.

## Parches de motor opcionales

```bash
mvforge patches list                                  # registro (ID, versión, descripción)
mvforge build -project /ruta/al/juego -formats web    # aplica [patches] enabled sobre la copia staging
```

Cada parche está versionado, es idempotente y se aplica **solo sobre la copia
staging** (el proyecto fuente nunca se modifica). Los dos nuevos evitan
anular funciones del motor para convivir con plugins heredados; `preload`
usa el patrón estándar de alias de `Scene_Boot` y está pensado para juegos
sin cifrar.

El catálogo tiene columnas `id,original,translation,ref` (RFC 4180, BOM UTF-8).
Un texto solo se aplica si el original sigue idéntico; los desfasados se
reportan y se dejan en el idioma original. Textos repetidos (p. ej. una opción
y su condición) comparten traducción automáticamente en la siguiente extracción.

## Qué hace (pipeline)

| Paso | Detalle |
| --- | --- |
| **Detección** | Reconoce proyectos MV (raíz o `www/`), título, resolución, plugins. |
| **AVIF** | Convierte PNG/JPG de `img/` a AVIF con **calidad configurable por subcarpeta** (default: 100 en todo, `pictures` 75). Usa el `avifenc` vendorizado (aom). |
| **Audio** | Purga los duplicados en formatos que el motor **nunca pide** en el destino (`.ogg` en escritorio; `+.m4a` solo en builds web, por Safari) y transcodifica todo el audio al **formato final** (`-audio-format opus\|vorbis\|mp3\|aac`, bitrate con `-audio-bitrate`; `keep` mantiene el WAV→OGG Opus 96k de siempre). Codificador: **ffmpeg vendorizado para ambas plataformas** (`third_party/audioconv/ffmpeg` en Linux y `ffmpeg.exe` en Windows, builds estáticos de BtbN 8.1 versionados en trozos `.partNN` ≤90 MB + `SHA256SUMS` — se reensamblan en streaming al caché del usuario en el primer uso, verificado por SHA-256; regenerables con `scripts/vendor_audioconv.sh`) o `ffmpeg` del sistema como respaldo; sin codificador el paso se omite con aviso. mp3/aac parchean `AudioManager.audioFileExt` a su extensión. |
| **Referencias** | Parchea el motor (`ImageManager.loadBitmap/reserveBitmap/requestBitmap` → `.avif`), reescribe literales `"X.png"`→`"X.avif"` y `"X.wav"`→`"X.ogg"` (solo nombres ya convertidos) en `data/*.json`, `js/**` e `index.html`, y el runtime taurin además resuelve `.png`→`.avif` con *fallback* en tiempo de ejecución. |
| **Poda** | Detecta imágenes/audio no referenciados (incluido RTP por defecto) **y audio referenciado en formatos que el motor no puede cargar** (`.m4a`/`.mp3`/`.wav` cuando el destino pide `.ogg`) y los elimina **del release** con avisos de lo que queda en silencio — el proyecto original nunca se toca. |
| **Error log** | Inyecta `MVForgeErrorLogger.js` (+ bootstrap en `index.html`): captura `window.onerror`, promesas rechazadas, `SceneManager.catchException`, `Graphics.printError` y fallos de Bitmap **con stacktrace completo**, y escribe `error.log` junto al ejecutable vía el comando `mvforge_error_log` del runtime taurin. |
| **WebView** | Diagnóstico del sistema: WebKitGTK 4.1 (Linux) / WebView2 (Windows), versión, obsolescencia (mín. 2.40) y soporte **AVIF nativo** con instrucciones de instalación/compilación si falta. |
| **Runtime** | Empaqueta el binario **taurin** vendorizado (Linux: glibc ≤ 2.34 → Ubuntu 22.04+; Windows: WebView2). En Linux incluye `lib/libdav1d.so.7` y **transcodifica AVIF→PNG al vuelo** si el WebKitGTK del usuario no soporta AVIF (Ubuntu 22.04). |
| **Empaquetado** | Portable **7z LZMA2 -mx=9**, **web zip** (index.html en la raíz, avisos de rutas absolutas/`http://`), instalador **SFX de Windows** (autoextraíble con shortcut + registro de desinstalación), **.deb** (pure Go), **AppImage** (squashfs-xz), e `install.sh`. |

## Diagnóstico previo (doctor)

`mvforge doctor -project DIR` (alias: `mvforge check`) analiza el proyecto sin
modificarlo e informa: integridad del núcleo (8 archivos del CoreScript y si el
proyecto usa el CoreScript comunitario RPG-MV-Ace o el oficial), plugins sin
archivo, webview y runtime taurin disponibles, tamaños por extensión de
img/audio, candidatos a poda, **referencias rotas** (caras, personajes, parallaxes,
títulos, imágenes de eventos códigos 101/231 y audio 132/133/241/245/249/250) y
un veredicto final (`ok` / `avisos` / `problemas`).

## Interfaces

- **CLI**: `mvforge build|doctor|check|prune|convert|audio|install|version`
- **TUI**: `mvforge tui` (bubbletea)
- **MCP**: `mvforge mcp` (stdio) · `mvforge mcp-http -addr :3333`
  (HTTP streamable) — tools (`mvforge_build`, `mvforge_analyze_project`,
  `mvforge_check_webview`, `mvforge_version`) y **skills** como recursos
  (`mvforge://skills/{usage,build,config,troubleshooting}`) que enseñan al
  agente a usar la herramienta.
- **GUI**: `mvforge-gui` — Wails v3.1 + Svelte 5. Binario nativo para Linux
  (backend **purego**: GTK3 + WebKit2GTK 4.1 por dlopen, sin cgo, funciona en
  Ubuntu 22.04) y Windows (WebView2), más un modo navegador de respaldo (Go
  puro). El frontend (Svelte) y la API HTTP+SSE (`internal/guiapi`) son
  idénticos en ambos modos. Compilación:
  - navegador: `go build ./cmd/mvforge-gui`
  - wails Linux: `CGO_ENABLED=0 go build -tags "wails,purego,gtk3" -o mvforge-gui-wails ./cmd/mvforge-gui`
  - wails Windows (cross desde Linux, requiere mingw-w64):
    `CGO_ENABLED=1 GOOS=windows CC=x86_64-w64-mingw32-gcc go build -tags wails -o mvforge-gui.exe ./cmd/mvforge-gui`

## Configuración (`mvforge.toml`, opcional)

```toml
[avif]
default_quality = 100
[avif.folders]        # calidad por subcarpeta de img/
pictures = 75

[conversions]         # control fino de la compresión AVIF y el caché
preset = "balanced"  # balanced (default) | fast | max
effort = -1           # -1 = sigue al preset; 0 lento/mejor … 10 rápido
cache = true          # conversiones persistentes entre builds/variants

[audio]
enabled = true        # purga de formatos muertos + WAV→OGG Opus (modo keep)
# format = "keep"     # formato final: keep|opus|vorbis|mp3|aac — todo el
                      # audio se transcodifica a él (opus/vorbis viajan en
                      # .ogg; mp3/aac parchean audioFileExt)
# bitrate = 0         # kbit/s objetivo (0 = default del formato: opus 64,
                      # vorbis 80, mp3/aac 96)
# keep_exts = []      # extensiones de audio conservadas; vacío = auto
                      # (.ogg; +.m4a si el build incluye formato web)

[prune]
enabled = true
keep_system_img = true
keep = []             # p.ej. "img/ui/**"

[package]
compression = "max"   # store|fast|normal|max
```

## Sin conexión (offline)

El repositorio vendoriza **todo**:
- `vendor/` — dependencias Go (`go build -mod=vendor` funciona sin red).
- `third_party/taurin/` — fuente del runtime (parcheado por mvforge).
- `third_party/taurin-bin/{linux,windows}/` — runtimes precompilados.
- `third_party/avifenc/` — avifenc + librerías (Ubuntu 22.04+).
- `third_party/audioconv/opusenc` — binario opusenc estático (opus-tools 0.2 +
  libopus 1.5.2 + libopusenc 0.3 + libogg 1.3.5, BSD) compilado con
  `scripts/build_opustools_static.sh`; no requiere glibc concreta.
- `third_party/{7zz,sfx,appimage,squashfs}/` — 7-Zip, módulo SFX (compilado
  del LZMA SDK oficial), runtime AppImage y mksquashfs.

Recompilar taurin: `scripts/build_taurin_linux.sh` (sysroot Ubuntu 22.04),
`scripts/build_taurin_windows.sh` (cross mingw-w64).

### Compatibilidad glibc del runtime Linux (wry)

El `taurin` vendorizado se enlaza contra un **sysroot jammy** (Ubuntu 22.04,
glibc 2.35) y requiere como máximo **GLIBC_2.34** (verificado con
`objdump -T`); `libdav1d.so.7` también se compila contra ese sysroot
(máx. 2.34). El binario NO requiere símbolos de glibc ≥ 2.35, así que corre
en Ubuntu 22.04 y cualquier distro posterior (el techo real lo pone
WebKitGTK 4.1, que jammy ya trae). Ir por debajo de 2.35 no es práctico para
el runtime wry: las distros con glibc < 2.35 no incluyen webkit2gtk-4.1.

Reproducir el sysroot en espacio de usuario (sin root ni chroot):

```sh
python3 scripts/rebuild_jammy.py        # rootfs jammy + cierre -dev en work/jammy
bash scripts/build_dav1d_jammy.sh       # libdav1d.so.7 vendida (GLIBC ≤ 2.34)
bash scripts/build_taurin_linux.sh      # taurin (GLIBC ≤ 2.34, rpath $ORIGIN)
```

`scripts/rebuild_jammy.py` resuelve el cierre de dependencias de los paquetes
`-dev` contra los índices de jammy/jammy-updates/jammy-security, extrae los
`.deb` con `dpkg-deb -x` y **reescribe los symlinks absolutos** del sysroot
como relativos (si no, el enlace resolvería `.so` del host — p. ej. dbus de
Debian trixie arrastra `sd_listen_fds` de systemd y el link falla o exige
glibc nueva). Además de la verificación con `objdump -T`, la prueba
end-to-end recomendada es ejecutar el release dentro del userland jammy
(loader 2.35 + libs de jammy vía bind-mount en un `unshare -Ur --mount`).

## Tests

```sh
go test ./...        # unitarios + integración (fixture + binarios reales vendorizados)
```

Cubren: detección de proyecto, config, reescritura de referencias, auditoría
de recursos, conversión (avifenc real), inyección del logger, parser ELF de
NEEDED (contra el WebKitGTK real de Ubuntu 22.04), pipeline completo, .deb,
SFX de Windows y AppImage (generaciones reales), y servidor MCP (cliente
in-memory sobre el SDK oficial).

## Notas

- El objetivo de tamaño se logra combinando AVIF (img −79% en Claire's Quest),
  poda (−658 MB de RTP de audio sin usar en ese juego) y LZMA2/squashfs-xz.
- En sandboxes/restricciones de kernel, WebKitGTK puede fallar al arrancar
  JavaScriptCore (Gigacage); en un escritorio normal (Ubuntu 22.04) funciona.
- Licencias: código propio MIT; taurin BSD-3 (vendorizado); 7-Zip LGPL;
  avifenc/libaom BSD-2; AppImage runtime MIT.
