#!/bin/bash
# build_taurin_windows.sh — Cross-compila el taurin vendorizado para Windows x86_64
# (x86_64-pc-windows-gnu, self-contained: rust-lld + CRT de rustup).
# En Windows no se enlaza dav1d (WebView2 decodifica AVIF nativamente).
# Requiere: rustup target x86_64-pc-windows-gnu y windres de mingw (binutils-mingw-w64)
# extraído en $MINGW (para embeber el icono .ico con embed-resource).
set -e
cd "$(dirname "$0")/../third_party/taurin/src-tauri"

MINGW="${MINGW_DIR:-/home/z/my-project/work/mingw}"
if [ -d "$MINGW/usr/bin" ]; then
  export PATH="$MINGW/usr/bin:$PATH"
  export LD_LIBRARY_PATH="$MINGW/usr/lib/x86_64-linux-gnu:${LD_LIBRARY_PATH:-}"
fi

export PATH="$HOME/.cargo/bin:$PATH"
export CARGO_INCREMENTAL=0

echo "=== cargo build --release --target x86_64-pc-windows-gnu ==="
cargo build --release --target x86_64-pc-windows-gnu 2>&1 | tail -20

BIN=target/x86_64-pc-windows-gnu/release/taurin.exe
ls -la "$BIN"
echo "=== dependencias (debe ser mínimas: WebView2 via sistema) ==="
if command -v x86_64-w64-mingw32-objdump >/dev/null; then
  x86_64-w64-mingw32-objdump -p "$BIN" | grep "DLL Name" | head -10
else
  objdump -p "$BIN" 2>/dev/null | grep "DLL Name" | head -10 || true
fi
echo "=== BUILD WINDOWS OK ==="
