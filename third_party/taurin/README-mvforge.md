# Parches mvforge sobre upstream taurin

`third_party/taurin` es un vendoring de <https://github.com/choonarine/taurin>
(rama `main`) más una capa de parches de integración con mvforge. Este archivo
es el registro de cada parche: si se actualiza el upstream, reaplica esta
lista (o extrae el upstream nuevo y vuelve a escribir los diff de abajo).

## Diff contra upstream (choonarine/taurin@main)

| Archivo | Cambio | Motivo |
|---|---|---|
| `src-tauri/src/bridge/commands.rs` | + comando `mvforge_error_log` | El plugin `MVForgeErrorLogger` que mvforge inyecta en el juego escribe los errores de runtime en `error.log` junto al ejecutable vía este comando nativo |
| `src-tauri/src/runtime/app.rs` | registra `mvforge_error_log` | Activar el comando anterior |
| `src-tauri/src/protocol/rpg_maker_assets.rs` | `respond_asset()` + `read_with_image_fallback()` | 1) Transcodifica AVIF→PNG al vuelo cuando el WebView del sistema no decodifica AVIF (WebKitGTK antiguo); 2) resuelve referencias que quedaron apuntando al PNG/JPG original o con otra mayúscula/minúscula (juegos creados en Windows) probando el gemelo `.avif` y una búsqueda case-insensitive |
| `src-tauri/src/runtime/mod.rs` | `rpg_maker_project` → `pub(crate)` | Visibilidad para los módulos que usan `exe_path()` |
| `src-tauri/src/runtime/rpg_maker_project.rs` | + `exe_path()` | Resuelve el ejecutable con fallback a `argv[0]` cuando `/proc/self/exe` no está disponible (contenedores/chroot: entornos de build de mvforge) |
| `src-tauri/Cargo.toml` | `image` con feature `avif-native` (solo no-Windows) + `[patch.crates-io] tauri-build` | Decodificación AVIF nativa (dav1d) en Linux para la transcodificación; tauri-build parcheado arregla la resolución del target-dir con cargo moderno, sin la cual el cross-build a `x86_64-pc-windows-gnu` falla |
| `patched/tauri-build/` (directorio nuevo) | Copia de tauri-build con el parche del target-dir | Ídem — se aplica vía `[patch.crates-io]` |
| `.gitignore` de este subdir | ignora `target/` | Higiene del vendoring |

## Parches de tauri-build (`patched/tauri-build`)

`tauri-build` (crates.io) resuelve el target-dir suponiendo el layout de
cargo antiguo; con `build-dir` de cargo ≥1.60 el `x86_64-pc-windows-gnu`
cross-build rompe. El parche detecta ambos layouts. Se sincroniza con:

    cd patched/tauri-build && cargo update -p tauri-build  # no: es una copia
    # actualizar = copiar la nueva versión de crates.io y reaplicar el parche
    # del target-dir (ver git log del subdir).

## Cómo actualizar el upstream

1. `git -C third_party/taurin fetch <upstream>` y merge/rebase de `main`.
2. Verificar que la tabla de arriba sigue aplicando (los parches son
   aditivos: `mvforge_error_log`, `respond_asset`, `read_with_image_fallback`,
   `exe_path`).
3. Recompilar ambos flavors con `scripts/build_taurin_linux.sh` y
   `scripts/build_taurin_windows.sh` (el flavor cef ya no se compila: ver
   `third_party/taurin-bin/README.md`).
