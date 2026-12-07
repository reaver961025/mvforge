#!/bin/bash
# build_taurin_cef_windows.sh — variante del runtime taurin con el runtime CEF
# de Tauri 3.0 (tauri-runtime-cef): el release lleva su propio Chromium en vez
# de WebView2. El resultado se instala en
# third_party/taurin-bin/windows/taurin-cef.exe (junto al wry, nunca lo
# reemplaza).
#
# Requisitos frente a build_taurin_windows.sh:
#   - el Cargo.toml de taurin declara la feature del runtime cef
#     (Tauri 3.0 / tauri-runtime-cef): tauri = { features = ["runtime-cef"] }
#   - para ENLAZAR hace falta la distribución CEF (cef-rs la descarga según
#     CEF_SDK_DIR); para empaquetar, el bundle cef se aporta con
#     [runtime] cef_dir (icudtl.dat, libcef.dll, chrome_elf.dll, *.pak).
# Nota: con cef el AVIF no lo resuelve el transcodificador dav1d de taurin
# sino el propio Chromium; el resto del pipeline no cambia.
set -e
cd "$(dirname "$0")/../third_party/taurin/src-tauri"

MINGW="${MINGW_DIR:-/home/z/my-project/work/mingw}"
if [ -d "$MINGW/usr/bin" ]; then
  export PATH="$MINGW/usr/bin:$PATH"
fi

export PATH="$HOME/.cargo/bin:$PATH"
export CARGO_INCREMENTAL=0

echo "=== cargo build --release --features runtime-cef --target x86_64-pc-windows-gnu ==="
cargo build --release --features runtime-cef --target x86_64-pc-windows-gnu 2>&1 | tail -20

BIN=target/x86_64-pc-windows-gnu/release/taurin.exe
ls -la "$BIN"
DEST="$(cd ../.. && pwd)/taurin-bin/windows/taurin-cef.exe"
cp -f "$BIN" "$DEST"
echo "instalado en $DEST (mvforge lo localiza con runtime=cef)"
echo "=== BUILD TAURIN-CEF WINDOWS OK ==="
