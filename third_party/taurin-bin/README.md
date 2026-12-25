# taurin-bin — runtimes vendoreados

Ejecutables precompilados que mvforge instala en los releases. Se buscan aquí
(`third_party/taurin-bin/<plataforma>/`) o en `$MVFORGE_THIRD_PARTY/taurin-bin/`.

## Contenido

| Plataforma | Archivo | Engine | Origen |
|---|---|---|---|
| linux | `taurin` (12 MB, stripped) + `lib/libdav1d.so.7` | wry | choonarine/taurin + parches mvforge (ver `third_party/taurin/README-mvforge.md`), compilado con `scripts/build_taurin_linux.sh`. **v0.16.3: re-vendorizado con el build v0.15.0** (aspect_keeper: ventana anclada al aspecto, resize con geometry hint, fullscreen) — el binario anterior era una build pre-v0.15.0 sin esa función y los releases de juego salían con la ventana fija |
| linux | `taurin-cef` (772 KB, stripped) | cef | **cefsimple oficial precompilado** de la distribución CEF 158.0.7+g8900448 / Chromium 158.0.8127.108 (canal stable, `linux64`), vendorizado stripped |
| windows | `taurin.exe` (19 MB, stripped) + `WebView2Loader.dll` | wry | choonarine/taurin + parches mvforge, cross-compilado con `scripts/build_taurin_windows.sh`. **v0.16.3: re-vendorizado con aspect_keeper** (ventana redimensionable con proporción anclada, corrección reactiva al soltar el arrastre — Win32 no expone `WM_SIZING` desde tao). El binario anterior era la build v0.8.1 sin esa función (ventana fija). Fix del código: el debounce de la corrección usa un hilo propio (`std::thread`) en lugar de `tokio::time::sleep` (tokio no es dependencia del crate y la rama genérica no-GTK no compilaba) |
| windows | `taurin-cef.exe` (4.5 MB) | cef | **cefclient oficial precompilado** de la misma distribución CEF (`windows64`, canal stable), vendorizado tal cual |

Los binarios de Linux van **stripped** (`strip --strip-unneeded`): el ELF
carga igual (verificado: `taurin-cef` arranca con el bundle CEF vendorizado
— ICU/pak cargan; en entorno headless solo falta `$DISPLAY`) y se tira el
lastre de símbolos de depuración: `taurin` 16→12 MB y `taurin-cef`
2.6 MB→772 KB. Los `.exe` de Windows ya llegan stripped de fábrica
("stripped to external PDB").

## Procedencia y verificación

- **CEF**: sha1 del tarball oficial verificado contra `index.json` de
  cef-builds (linux: `bb92ffd0…`, windows standard: `b6d85537…`).
  El lanzador linux (cefsimple) sale del tarball *client* y el de windows
  (cefclient) del tarball *client* `windows64` — ambos canal stable,
  CEF 158.0.7+g8900448+chromium-158.0.8127.108.
- **wry**: se compila desde `third_party/taurin` (upstream
  `choonarine/taurin` + parches de integración documentados en
  `third_party/taurin/README-mvforge.md`).
- Licencias: BSD-3-Clause (taurin), BSD (libavif/CEF/Chromium),
  LGPL/GPL con excepción (7-Zip).

Ambos lanzadores van vendorizados en el repo — no hay nada que descargar ni
compilar. Los recursos Chromium completos (libcef, icudtl.dat, *.pak,
locales) los aporta la distribución vendorizada en
`third_party/cef/packages` (ver `third_party/cef/README.md`) y se instalan
junto al lanzador en cada release (`-runtime cef`).

## Por qué lanzadores oficiales en vez de "taurin-cef" compilado

El runtime CEF de Tauri (`tauri-runtime-cef`) requiere compilar taurin con
enlaces nativos CEF por plataforma. mvforge no compila nada: usa los
lanzadores de referencia que publica el propio proyecto CEF (cefsimple en
linux, cefclient en windows) con los switches necesarios:

    --no-sandbox --allow-universal-access-from-files --url=file://www/index.html

`--allow-universal-access-from-files` reproduce el patrón de RPG Maker MV
(XHR a `data/*.json` desde `file://`); sin sandbox porque el juego es local.
La distribución CEF (libcef + recursos) se instala junto al lanzador: el
release lleva su propio Chromium, sin depender del WebView del sistema.

### Tamaño de la ventana (v0.12.3)

Ambos lanzadores oficiales miden **800x600 fijos** (cefsimple:
`GetPreferredSize` → `CefSize(800, 600)`; cefclient views:
`kDefaultWidth/Height = 800/600`) y **no aceptan ningún switch de tamaño**
(no existe `--window-size` ni en cefsimple ni en cefclient). mvforge
compensa sin recompilar:

- **Windows (cefclient)**: pre-siembra `userdata/Local State` con la
  preferencia `cefclient.window_restore` (state normal + bounds = la
  resolución de `package.json`; ver `pkg/taurinrt.SeedCefWindowPrefs`) y
  pasa `--cache-path="<gamedir>/userdata"` — cefclient restaura esas bounds
  al arrancar y abre la ventana al tamaño del juego.
- **Linux (cefsimple)**: no tiene ventana restaurable; el parche
  `resolution` (siempre activo desde v0.12.3) activa el modo stretch del
  propio motor MV y el juego escala a la ventana con aspecto preservado.
- Ambos: `--cache-path` además hace que el localStorage del juego
  persista entre sesiones (sin cache dir, CEF usa almacenamiento en
  memoria y los datos web se pierden al cerrar).

