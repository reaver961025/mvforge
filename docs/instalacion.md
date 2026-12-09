# Instalación de mvforge

mvforge se distribuye como **zips de release autocontenidos**: cada zip trae los
binarios (`mvforge`, `mvforge-gui`) y la carpeta `third_party/` completa (CEF
precompilado, runtimes taurin wry/cef, 7zz, avifenc, opusenc, módulo SFX, runtime
AppImage y mksquashfs). No hay que compilar nada ni descargar dependencias
después.

## Requisitos

| Plataforma | Requisito |
| --- | --- |
| Linux | glibc ≤ 2.34 como objetivo (compilado para Ubuntu 22.04+). El runtime `wry` de los juegos necesita WebKitGTK 4.1 en la máquina del jugador; el propio mvforge solo necesita lo que trae el zip. |
| Windows | Windows 10/11 x64. El runtime `wry` usa WebView2 (incluido en Windows 10+). |

Para **compilar desde el código** (opcional): Go 1.22+ y `go build -mod=vendor
./cmd/mvforge` — el repo trae todas las dependencias en `vendor/` y todos los
binarios de terceros en `third_party/`, funciona sin red.

## Linux

```sh
# 1. Descargar el zip del release (o desde la página de Releases del repo)
curl -LO https://github.com/reaver961025/mvforge/releases/download/v0.12.0-linux/mvforge-v0.12.0-linux-amd64.zip

# 2. Descomprimir donde quieras tenerlo
mkdir -p ~/apps
unzip mvforge-v0.12.0-linux-amd64.zip -d ~/apps/

# 3. Dar permisos de ejecución
chmod +x ~/apps/mvforge/mvforge ~/apps/mvforge/mvforge-gui

# 4. (Opcional) enlazar al PATH
sudo ln -s ~/apps/mvforge/mvforge /usr/local/bin/mvforge
sudo ln -s ~/apps/mvforge/mvforge-gui /usr/local/bin/mvforge-gui

# 5. Verificar (el doctor confirma que encuentra los binarios vendorizados)
mvforge version
mvforge doctor -project /ruta/a/tu/juego
```

## Windows

1. Descarga `mvforge-v0.12.0-windows-amd64.zip` desde la página de Releases.
2. Descomprímelo donde quieras (p. ej. `C:\apps\mvforge`).
3. Ejecuta `mvforge.exe` (CLI) o `mvforge-gui.exe` (interfaz gráfica).

No requiere instalación ni permisos de administrador. Para usarlo cómodo desde
PowerShell, añade la carpeta al `PATH` o usa la ruta completa.

## Reglas de ubicación (importante)

El binario localiza `third_party/` en este orden (`pkg/taurinrt`):

1. La ruta de la variable de entorno `MVFORGE_THIRD_PARTY`, si está definida.
2. `./third_party` relativo al directorio de trabajo.
3. `<dir del ejecutable>/third_party` y hasta **dos niveles por encima**.

Por eso:

- **Descomprime el zip completo** y no muevas los binarios fuera de su carpeta.
- Si por cualquier motivo necesitas separarlos, define
  `MVFORGE_THIRD_PARTY=/ruta/al/third_party`.

## Verificación

```sh
mvforge version          # → mvforge 0.11.1
mvforge check_webview    # (desde MCP) — o desde CLI:
mvforge doctor -project DIR
```

El doctor reporta, entre otras cosas, el estado del runtime taurin vendorizado;
si falta algo dirá p. ej. `cef: no vendorizado (third_party/taurin-bin/<plat>/taurin-cef)`.

## ¿Y el `install.sh`?

El `install.sh` que aparece junto a cada build de un juego **no instala
mvforge**: es el instalador del juego generado para el jugador final. Ver
[artefactos.md](artefactos.md).

## Actualizar

Descarga el zip de la nueva versión y descomprímelo en una carpeta nueva (o
sobrescribe la anterior si no la necesitas). mvforge no guarda estado global:
todo lo que produce va al directorio de salida que le indiques.
