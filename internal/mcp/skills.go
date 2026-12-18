package mcp

// Skills (recursos) que explican a los agentes cómo usar mvforge.

const skillUsage = `# Skill: uso de mvforge

mvforge genera releases mejorados de juegos RPG Maker MV:
convierte img/ a AVIF, reescribe todas las referencias (data JSON + JS +
plugins), poda recursos no usados, inyecta un logger de errores con
stacktrace y empaqueta con el runtime **taurin** (Rust) en lugar de NW.js.

## Flujo recomendado
1. ` + "`mvforge_analyze_project`" + ` sobre la carpeta raíz del juego (la que tiene
   index.html, js/, data/, img/, audio/). Revisa tamaños y la poda en seco.
2. ` + "`mvforge_check_webview`" + ` para saber si el sistema puede ejecutar el runtime
   (WebKitGTK 4.1 en Linux, WebView2 en Windows) y si soporta AVIF nativo.
3. ` + "`mvforge_build`" + ` con project, platform (linux/windows) y formats
   (portable, web, sfx, deb, appimage). Opcional: quality por subcarpeta.
4. Recoge los artifacts devueltos (rutas de .7z, .exe, .deb, .AppImage).

## Reglas de oro
- Nunca modifiques el proyecto original: mvforge SIEMPRE trabaja sobre una
  copia staging (garantizado por diseño).
- La calidad AVIF es 0-100 por subcarpeta de img/ (default 100, pictures 75).
- En Windows el runtime usa WebView2 (AVIF nativo); en Linux taurin
  transcodifica AVIF→PNG si el WebKitGTK no soporta AVIF.
`

const skillBuild = `# Skill: receta completa de build

Ejemplo canónico (juego en /games/mijuego, Linux, todos los formatos):

` + "```json" + `
{"project": "/games/mijuego", "platform": "linux", "formats": ["portable","web","deb","appimage"], "out": "/out"}
` + "```" + `

Con calidad personalizada:
` + "```json" + `
{"project": "/games/mijuego", "platform": "linux", "quality": {"pictures": 85, "titles1": 100, "faces": 90}}
` + "```" + `

Windows (instalador SFX + portable):
` + "```json" + `
{"project": "/games/mijuego", "platform": "windows", "formats": ["portable","sfx"], "out": "/out-win"}
` + "```" + `

Resultado (buildOut.artifacts): lista de archivos con kind y mb.
- portable7z → <Juego>.7z (máxima compresión LZMA2 por defecto)
- sfx → <Juego>-setup.exe (autoextraíble: copia a %LOCALAPPDATA%,
  acceso directo, entrada de desinstalación)
- deb → paquete Debian (instala en /opt con .desktop)
- appimage → AppImage squashfs-xz (máxima compresión de disco)
- web → <Juego>-web.zip (index.html en la raíz: descomprime en cualquier
  hosting estático o súbelo a itch.io como juego HTML5)
- installsh → install.sh para el 7z portable

Errores comunes: "runtime taurin no vendored" → faltan los binarios
precompilados en third_party/taurin-bin/<plataforma> (el repo los incluye).
`

const skillConfig = `# Skill: configuración

mvforge usa TOML (opcional). Defaults incorporados:

` + "```toml" + `
[avif]
enabled = true
default_quality = 100   # 0-100
[avif.folders]          # calidad por subcarpeta de img/
pictures = 75

[conversions]           # control fino de la compresión AVIF y el caché
preset = "balanced"     # balanced (default) | fast | max
effort = -1             # -1 = sigue al preset; 0 lento/mejor … 10 rápido
cache = true            # conversiones persistentes entre builds/variants

[prune]
enabled = true
keep_system_img = true  # img/system siempre (el motor la usa)
keep = []               # globs extra a conservar: "img/ui/**"

[error_log]
enabled = true

[package]
compression = "max"     # store|fast|normal|max
formats = ["portable"]
` + "```" + `

La calidad se mapea a cuantizadores AV1 (100 ≈ sin pérdida visible).
Chroma: 4:4:4 para calidad ≥90, 4:2:0 por debajo.

Presets de compresión (avifenc -s): balanced = effort 5 (ratio/tiempo
equilibrados, default), fast = 8, max = 2. El effort explícito (config o
CLI -effort) gana al preset. El caché de conversiones (AVIF y audio) vive
fuera del árbol del juego — <padre-del-root>/.mvforge-cache, nunca junto a
index.html: la clave mezcla hash del archivo + calidad + effort + bitrate +
versión de avifenc/codificador — cambiar un parámetro re-codifica (nunca
reusa una conversión con otros ajustes) y los builds repetidos o las
variantes de idioma reutilizan todo.
`

const skillTroubleshooting = `# Skill: diagnóstico

- **WebView no encontrado (Linux)**: instalar libwebkit2gtk-4.1-0
  (Ubuntu/Debian), webkit2gtk4.1 (Fedora/Arch).
- **WebKitGTK obsoleto**: tauri v2 necesita ≥ 2.40; actualizar el paquete.
- **AVIF nativo**: Ubuntu 22.04 NO trae AVIF en WebKitGTK — no es problema:
  el runtime taurin vendorizado transcodifica AVIF→PNG al vuelo (dav1d
  incluido en lib/). Para AVIF nativo: distro ≥ 24.04 o compilar WebKitGTK
  con -DUSE_AVIF=ON.
- **Windows**: WebView2 viene con Edge; si falta, instalar el Evergreen
  Runtime desde microsoft.com.
- **El juego arranca pero sin imágenes**: revisa error.log junto al
  ejecutable (el plugin inyectado registra fallos de carga de bitmaps con
  stacktrace).
- **Contenedores/sandboxes**: WebKitGTK puede crashear en el arranque de
  JavaScriptCore (Gigacage) en kernels muy restringidos; ejecutar en un
  entorno normal de escritorio.
`
