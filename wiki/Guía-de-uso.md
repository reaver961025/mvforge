# Guía de uso

De cero a tu primer release. Si aún no has instalado mvforge, empieza por
[Instalación](Instalación).

## Paso 1 — Diagnosticar (siempre)

```sh
mvforge doctor -project /ruta/a/tu/juego
```

**Solo lectura**: nunca modifica el proyecto. Lee el veredicto (`ok` /
`avisos` / `problemas`) antes de construir. Fíjate sobre todo en:

- **Referencias rotas** (fallarán en el juego tal cual).
- Plugins declarados en `plugins.js` sin archivo correspondiente.
- Candidatos a poda (MB liberables).
- Estado del webview (si tu sistema no soporta AVIF, el release incluirá el
  fallback — no es bloqueante).
- Integridad del núcleo (8 archivos del CoreScript) y versión del core
  (oficial vs RPG-MV-Ace, pixi).

## Paso 2 — Construir

Elige la interfaz según tu gusto (todas hacen lo mismo):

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
Enter para construir. Paso 3: mira el resumen final (avif/audio/poda/artefactos
con MB).

### Opción C: GUI (escritorio)

```sh
mvforge-gui
```

Pon la ruta → **Analizar** (chips con todo el diagnóstico) → configura
plataforma/runtime/formatos → **⚒ Construir release** con barra de progreso y
cancelar. La GUI también aplica localización desde CSV.

### Opción D: MCP (deja que un agente IA lo haga)

Configura el servidor en tu cliente MCP y pídeselo en lenguaje natural:
*"construye un release web de /games/mijuego para itch.io"*. Ver
[Interfaces TUI/GUI/MCP](Interfaces-TUI-GUI-MCP).

## Paso 3 — Recoger el resultado

Todo queda en `dist-cli/` (o el `-out` que pusiste). Catálogo completo en
[Artefactos del build](Artefactos-del-build). Lo esencial:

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

### Juego con assets cifrados (rpgmvp/rpgmvo/rpgmvm)

```sh
mvforge decrypt -project DIR     # deja los assets en claro (clave de System.json)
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
