# Guía de uso: de cero a tu primer release

Esta es la guía completa y recomendada. Las demás páginas profundizan cada
tema: [instalacion.md](instalacion.md) · [cli.md](cli.md) ·
[interfaces.md](interfaces.md) · [artefactos.md](artefactos.md).

## El mapa mental

mvforge toma un proyecto RPG Maker MV y produce **releases listos para
distribuir**, más ligeros y con mejor runtime:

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

## Paso 0 — Instalar

Descarga el zip de [Releases](https://github.com/reaver961025/mvforge/releases)
que corresponda a tu sistema y descomprímelo completo (binarios + `third_party/`
van juntos). Detalle en [instalacion.md](instalacion.md).

```sh
mvforge version    # sanity check
```

## Paso 1 — Diagnosticar (siempre)

```sh
mvforge doctor -project /ruta/a/tu/juego
```

Lee el veredicto (`ok` / `avisos` / `problemas`) antes de construir. Fíjate
sobre todo en: **referencias rotas** (fallarán en el juego), plugins sin
archivo, candidatos a poda (MB liberables) y el estado del webview (si tu
sistema no soporta AVIF, el release incluirá el fallback — no es bloqueante).

## Paso 2 — Construir

Elige la interfaz según tu gusto (las tres hacen lo mismo):

### Opción A: CLI (reproducible, ideal para repetir)

```sh
# Release Linux completo
mvforge build -project /ruta/al/juego -formats portable,web,deb,appimage

# Release Windows (cross desde Linux)
mvforge build -project /ruta/al/juego -platform windows -formats portable,sfx,web -out dist-win
```

### Opción B: TUI (wizard en la terminal)

```sh
mvforge tui
```

Paso 1: escribe la ruta del proyecto → Enter. Paso 2: `Tab` cambia plataforma,
`e` el runtime, `←/→` la calidad de pictures, `F`+`Espacio` los formatos →
Enter para construir. Paso 3: mira el resumen final (avif/audio/poda/artefactos).

### Opción C: GUI (escritorio)

```sh
mvforge-gui
```

Pon la ruta → **Analizar** (chips con todo el diagnóstico) → configura
plataforma/runtime/formatos → **⚒ Construir release** con barra de progreso y
cancelar. La GUI también aplica localización desde CSV.

### Opción D: MCP (deja que un agente IA lo haga)

Configura el servidor en tu cliente MCP y pídeselo en lenguaje natural:
*"construye un release web de /games/mijuego para itch.io"*. El agente tiene
tools para analizar, hacer doctor, construir, localizar y descifrar — ver
[interfaces.md](interfaces.md#mcp--mvforge-mcp).

## Paso 3 — Recoger el resultado

Todo queda en `dist-cli/` (o el `-out` que pusiste). Catálogo completo de
artefactos y qué recibe el jugador en [artefactos.md](artefactos.md). Lo
esencial:

| Quieres distribuir en… | Sube/entrega |
| --- | --- |
| itch.io o web | `Juego-web.zip` (como juego HTML5) |
| Descarga directa Linux | `Juego.7z` + `install.sh` (o el `.deb`/AppImage) |
| Descarga directa Windows | `Juego.7z` o `Juego-setup.exe` |

**Prueba siempre el artefacto antes de publicarlo**: descomprime el 7z y
ejecuta `start.sh`/`start.bat` en una máquina limpia; el release inyecta un
logger de errores que escribe `error.log` junto al ejecutable si algo falla en
runtime — ese archivo es tu primera pista de soporte.

## Flujos comunes

### Juego con assets cifrados (proyecto de MV con rpgmvp/rpgmvo)

```sh
mvforge decrypt -project DIR     # deja los assets en claro (usa la clave de System.json)
mvforge build -project DIR …     # el pipeline ya los ve como png/ogg
```

(Solo si el proyecto es tuyo o tienes permiso — mvforge no valida licencias.)

### Multiidioma

```sh
mvforge loc extract -project DIR -out textos.csv   # vuelca TODO el texto traducible
# …traduce la columna "translation" (IDs estables: re-extraer no pierde nada)…
mvforge build -project DIR -variants es,en         # base + paquetes -es y -en
```

### Iterar rápido, comprimir al final

```sh
mvforge build -project DIR -level 0     # store: build veloz para probar
mvforge build -project DIR              # final: -mx=9 por defecto
```

### Proyecto con core antiguo

```sh
mvforge core check -project DIR                          # qué versiones declara
mvforge core upgrade -project DIR -from CORE -out copia  # trasplanta core nuevo a una copia
```

## Solución de problemas rápida

| Síntoma | Causa probable / arreglo |
| --- | --- |
| `7zz no encontrado (third_party/7zz)` | El zip no se descomprimió completo o moviste el binario — mantén `third_party/` junto a `mvforge` o define `MVFORGE_THIRD_PARTY`. |
| `runtime taurin no vendored` | Faltan los binarios de `third_party/taurin-bin/<plataforma>` (el zip del release los incluye). |
| `install.sh` del juego: `necesitas 7-Zip` | La máquina del jugador no tiene 7zz/7z/7za — instala `p7zip-full` o entrega el AppImage/deb, que no lo necesitan. |
| AVIF no soportado por el webview | No es bloqueante: el release Linux incluye `libdav1d` y transcodifica AVIF→PNG al vuelo. |
| WebKitGTK viejo (< 2.40) en la máquina del jugador | Usa `-runtime cef` (Chromium embebido, sin dependencias del sistema) para máxima compatibilidad. |
| Build lento | La conversión AVIF es CPU-intensiva: usa `-preset fast` para iterar. El **caché de conversiones** (`<padre-del-root>/.mvforge-cache` — nunca dentro del árbol del juego —, on por defecto) hace que los builds repetidos y las variantes de idioma no re-codifiquen nada; baja también `-level` o `compression = "fast"`. |

Más diagnóstico: `mvforge doctor` y `mvforge patches list`; la skill MCP
`mvforge://skills/troubleshooting` está pensada para que un agente IA se
autodiagnostique.
