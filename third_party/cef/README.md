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
| Tipo | `minimal` (Release + Resources + headers + wrapper libcef_dll + cmake; sin Debug/tests) |

## Contenido

- `packages/cef_binary_<ver>_linux64_minimal.tar.bz2.partNN` — tarball oficial
  partido en trozos ≤90 MB (límite de 100 MB por archivo de GitHub).
- `packages/cef_binary_<ver>_windows64_minimal.tar.bz2.partNN` — ídem.
- `packages/SHA256SUMS` — sha256 del tarball completo reensamblado.

Los tarballs extraídos NO se versionan (`.gitignore`): se regeneran desde
`packages/` en cualquier momento.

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
3. `scripts/make_cef_packages.sh <linux.tar.bz2> <windows.tar.bz2>`.
4. Actualiza las constantes `Version`/`ChromiumVersion` de `pkg/cefvendor`.
5. Copia los lanzadores nuevos (`cefsimple` linux / `cefclient.exe`
   windows) del tarball *client* de la misma versión a
   `third_party/taurin-bin/<plat>/taurin-cef[.exe]` (van vendorizados en el
   repo, no hay script de descarga).

Los lanzadores (`taurin-cef` linux / `taurin-cef.exe` windows) provienen del
tipo *client* de la misma versión; los recursos Chromium del release salen
de estos paquetes *minimal*. Ver `third_party/taurin-bin/README.md`.

Comprueba en cada upgrade que el requisito de glibc de `Release/libcef.so`
sigue siendo ≤ 2.35 (`objdump -T Release/libcef.so | grep GLIBC_`) y que el
decodificador AVIF sigue incluido (`strings -a Release/libcef.so | grep dav1d`).
