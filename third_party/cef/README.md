# CEF vendorizado (Chromium embebido)

Distribución binaria **precompilada** del Chromium CEF (`cef-builds.spotifycdn.com`,
canal stable) vendorizada en el repo para que `mvforge build -runtime cef`
funcione **sin compilar nada** y sin configurar `[runtime] cef_dir`.

| | |
|---|---|
| Versión CEF | `158.0.7+g8900448` |
| Chromium | `158.0.8127.108` (stable) |
| Linux | `linux64` — enlaza como máximo contra **glibc 2.25** ⇒ compatible con Ubuntu 22.04 (glibc 2.35) y superiores |
| Windows | `windows64` |
| AVIF | decodificador **dav1d / image/avif** incluido de serie en ambos |
| Tipo | `minimal` optimizado al vendorizar (ver abajo) |
| Optimización | strip universal + contenido dev-only eliminado |

## Contenido

- `packages/cef_binary_<ver>_linux64_minimal.tar.bz2.partNN` — tarball oficial
  partido en trozos ≤90 MB (límite de 100 MB por archivo de GitHub).
- `packages/cef_binary_<ver>_windows64_minimal.tar.bz2.partNN` — ídem.
- `packages/SHA256SUMS` — sha256 del tarball completo reensamblado.

Los tarballs extraídos NO se versionan (`.gitignore`): se regeneran desde
`packages/` en cualquier momento. El marker del caché del usuario guarda
versión **y sha del tarball**: si los paquetes se regeneran (p.ej. nueva
optimización), mvforge re-extrae automáticamente aunque la versión no
cambie.

## Optimización del bundle

`make_cef_packages.sh` optimiza **todos los binarios de ambas plataformas**,
no solo `libcef`, antes de trocear:

1. **Strip universal** por magia de archivo (ELF `\x7fELF`, PE `MZ`):
   `strip --strip-unneeded` sobre `libcef.so`, `libvk_swiftshader.so`,
   `libvulkan.so.1`, `chrome-sandbox`, `libcef.dll`, `vk_swiftshader.dll`,
   `d3dcompiler_47.dll`, `dxcompiler.dll`, `vulkan-1.dll`, `chrome_elf.dll`,
   `bootstrap.exe`… El código ejecutable y las exportaciones dinámicas quedan
   intactos; se tira la tabla de símbolos y los datos de depuración.
2. **Dev-only fuera**: `include/` (~3.5 MB de headers), `libcef_dll/`
   (~2 MB del wrapper C++), `cmake/`, `bazel/` y `*.lib` (import-library de
   compilación) nunca entran en un release — solo servían para compilar
   contra el SDK. Flags `--keep-sdk` / `--keep-credits` / `--locales "es,en"`
   para conservarlos.
3. `CREDITS.html` (5.3 MB, no es runtime) fuera por defecto.

Resultado: **497 MB → 311 MB** de paquetes vendorizados; el `libcef.so`
extraído queda en **~272 MB** (el oficial de este canal llega ya sin las
secciones `.debug_*` de 1.4 GB — el strip aplica a todos los demás ELF y
al revés en canales futuros que sí las traigan). `libcef.dll` (288 MB) no
lleva debug embebido: sus símbolos van en un PDB externo, así que su
tamaño no cambia, pero también pasa por el strip (sin efecto).

Verificado tras la optimización: ELF/PE válidos, exportaciones dinámicas
intactas (247 en `libcef.so`, 254 en `libcef.dll`, 30 en `chrome_elf.dll`),
`dav1d`/AVIF presente, glibc ≤ 2.25, `chrome-sandbox` ejecutable, y
`taurin-cef` arranca con el bundle (carga ICU/pak; solo falta `$DISPLAY`
en entorno headless).

## Cómo lo usa mvforge

`mvforge build -runtime cef` (o `[runtime] engine = "cef"` en `mvforge.toml`):

1. Si `[runtime] cef_dir` está configurado, se usa esa distribución (acepta el
   bundle plano histórico o el layout oficial Release/ + Resources/).
2. Si no, `pkg/cefvendor` reensambla y extrae los paquetes vendorizados en
   streaming (Go puro, sin herramientas externas) al caché del usuario:
   `~/.cache/mvforge/cef/linux64` o `%LOCALAPPDATA%\mvforge\cef\windows64`,
   verificando el SHA-256 contra `SHA256SUMS`.
3. El release del juego recibe `Release/` + `Resources/` fusionados junto al
   lanzador (`libcef.so`/`libcef.dll`, `chrome_elf.dll`, `icudtl.dat`, `*.pak`,
   `locales/…`): el juego lleva **su propio Chromium**, sin depender del
   WebView del sistema.

`mvforge doctor` muestra el estado de la distribución vendorizada.

## Extracción manual (opcional)

Para usar la distribución directamente (por ejemplo como `CEF_SDK_DIR` al
compilar el runtime cef de taurin, o para inspeccionarla):

- Linux/macOS: `bash third_party/cef/extract_linux.sh`
- Windows (cmd): `third_party\cef\extract_windows.cmd`

Extraen en `third_party/cef/linux64/` y `third_party/cef/windows64/` con el
layout oficial (`Release/`, `Resources/`, `include/`, `libcef_dll/`, `cmake/…`).

## Actualizar a una CEF más nueva

1. Descarga los `_linux64_minimal` y `_windows64_minimal` nuevos de
   <https://cef-builds.spotifycdn.com> y anota su sha1 del `index.json`.
2. Actualiza `CEF_VERSION` y los dos `*_SHA1` de `scripts/make_cef_packages.sh`.
3. `scripts/make_cef_packages.sh <linux.tar.bz2> <windows.tar.bz2>`
   (el strip y el re-empaquetado son automáticos).
4. Actualiza las constantes `Version`/`ChromiumVersion` de `pkg/cefvendor`.
5. Copia los lanzadores nuevos (`cefsimple` linux / `cefclient.exe`
   windows) del tarball *client* de la misma versión a
   `third_party/taurin-bin/<plat>/taurin-cef[.exe]` (van vendorizados en el
   repo, no hay script de descarga).

Los lanzadores (`taurin-cef` linux / `taurin-cef.exe` windows) provienen del
tipo *client* de la misma versión; los recursos Chromium del release salen
de estos paquetes *minimal*. Ver `third_party/taurin-bin/README.md`.

Comprueba en cada upgrade que el requisito de glibc de `Release/libcef.so`
sigue siendo ≤ 2.35 (`objdump -T Release/libcef.so | grep GLIBC_`), que el
decodificador AVIF sigue incluido (`strings -a Release/libcef.so | grep dav1d`)
y que el strip dejó las exportaciones intactas (`nm -D --defined-only
Release/libcef.so | wc -l`).
