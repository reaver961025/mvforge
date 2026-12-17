# mvforge

**Builds de releases mejorados para juegos RPG Maker MV** — una sola herramienta
que convierte los gráficos a AVIF y el audio a un formato final configurable
(Opus/Vorbis/MP3/AAC con bitrate a elección), reescribe todas las
referencias, poda los recursos sin usar, cambia el runtime de NW.js a **taurin**
(Rust/Tauri), diagnostica el proyecto antes de construir y empaqueta todo (incluido
un **zip web HTML5** para hosts estáticos/itch.io) con la máxima compresión.

## Empezar por aquí

1. **[Instalación](Instalación)** — descargar el zip del release y dejarlo listo (2 minutos).
2. **[Guía de uso](Guía-de-uso)** — de cero a tu primer release: doctor → build → artefactos.
3. **[Referencia CLI](Referencia-CLI)** — todos los subcomandos y flags.
4. **[Interfaces TUI/GUI/MCP](Interfaces-TUI-GUI-MCP)** — el wizard de terminal, la interfaz gráfica y el servidor para agentes IA.
5. **[Artefactos del build](Artefactos-del-build)** — qué produce cada formato, qué recibe el jugador y qué hace `install.sh`.

## El mapa mental

```
Tu proyecto MV ──► mvforge ──► Juego.7z (portable)          para descomprimir y jugar
 (intacto, nunca      │       Juego-web.zip (HTML5)          para itch.io / hosting
  se modifica)        │       Juego-setup.exe (SFX)          instalador Windows
                      │       Juego.deb / Juego.AppImage     instalación nativa Linux
                      │       install.sh                     instalador del jugador
                      └── lo consigue convirtiendo img/→AVIF, wav→Opus,
                          podando lo no usado, reescribiendo referencias y
                          empaquetando con el runtime taurin (wry o cef)
```

Todo ocurre en una copia temporal (staging); tu carpeta de proyecto no se
toca. El diagnóstico (`doctor`) es de solo lectura.

## Las cuatro interfaces, en una tabla

| Interfaz | Comando | Ideal para |
| --- | --- | --- |
| CLI | `mvforge build …` | Scripts, CI, control fino de flags |
| TUI | `mvforge tui` | Explorar la herramienta desde la terminal |
| GUI | `mvforge-gui` | Uso de escritorio, análisis visual y build con progreso |
| MCP | `mvforge mcp` / `mcp-http` | Agentes IA (Claude, Cursor…) que construyen por ti |

Todas ejecutan el mismo pipeline (`pkg/pipeline.Run`).

## Inicio rápido

```sh
mvforge doctor -project /ruta/al/juego     # 1. diagnóstico (solo lectura)
mvforge build -project /ruta/al/juego -formats portable,web,deb,appimage   # 2. Linux
mvforge build -project /ruta/al/juego -platform windows -formats portable,sfx,web -out dist-win   # 3. Windows
```

## Requisitos

- **Para usar mvforge**: Linux (glibc ≤ 2.34 objetivo, Ubuntu 22.04+) o Windows
  10/11 x64. El zip del release trae todo (CEF, runtimes, 7zz, avifenc,
  opusenc…): sin descargas ni compilaciones extra.
- **Para el jugador**: el release `wry` usa el WebView del sistema (WebKitGTK
  4.1 en Linux — incluido en cualquier escritorio moderno —, WebView2 en
  Windows); el release `cef` lleva Chromium embebido y no depende de nada.

## Más información

- README del repo: novedades por versión, pipeline en detalle, tests.
- El propio binario enseña su uso: `mvforge` (sin argumentos) imprime la ayuda
  completa, y el servidor MCP expone skills (`mvforge://skills/…`) para que un
  agente IA aprenda a usarlo solo.
