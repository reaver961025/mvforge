#!/bin/bash
# build_taurin_linux.sh — Compila el taurin vendorizado para Linux (Ubuntu 22.04,
# glibc 2.35) enlazando contra el sysroot jammy desde el host.
# Requisitos: rustup en ~/.cargo y el sysroot jammy en /home/z/my-project/work/jammy.
#   Sysroot (espacio de usuario, sin root): python3 scripts/rebuild_jammy.py
#   dav1d 1.5 vendido (glibc <=2.35):      bash scripts/build_dav1d_jammy.sh
set -e
cd "$(dirname "$0")/../third_party/taurin/src-tauri"
REPO_ROOT="$(cd ../.. && pwd)"
JAMMY=/home/z/my-project/work/jammy
if [ ! -d "$JAMMY/usr/lib/x86_64-linux-gnu" ]; then
  echo "ERROR: sysroot jammy no encontrado en $JAMMY. Ejecuta: python3 scripts/rebuild_jammy.py"
  exit 1
fi
if ! "$REPO_ROOT/../.."/scripts/jammy-cc -print-sysroot >/dev/null 2>&1; then :; fi
if [ ! -x "$REPO_ROOT/../../scripts/jammy-cc" ]; then
  # scripts vive en el repo raíz de mvforge
  CC_WRAP="$(cd ../../.. && pwd)/scripts/jammy-cc"
  BIN_DIR="$(cd ../../.. && pwd)/scripts/jammy-bin"
else
  CC_WRAP="$REPO_ROOT/../../scripts/jammy-cc"
  BIN_DIR="$REPO_ROOT/../../scripts/jammy-bin"
fi

export PATH="$HOME/.cargo/bin:$PATH"
export PKG_CONFIG_SYSROOT_DIR=$JAMMY
export PKG_CONFIG_LIBDIR=$JAMMY/usr/lib/x86_64-linux-gnu/pkgconfig:$JAMMY/usr/share/pkgconfig:$JAMMY/usr/lib/pkgconfig:/usr/lib/x86_64-linux-gnu/pkgconfig:/usr/share/pkgconfig:/usr/lib/pkgconfig
export CC="$CC_WRAP"
export CXX="$CC_WRAP"
export CFLAGS="--sysroot=$JAMMY"
export CXXFLAGS="--sysroot=$JAMMY"
export RUSTFLAGS="-C linker=$CC_WRAP -C link-self-contained=no -C link-arg=-Wl,--allow-shlib-undefined -C link-arg=-Wl,-rpath,\$ORIGIN"
export CARGO_INCREMENTAL=0

echo "=== cargo build --release (sysroot jammy, glibc 2.35) ==="
cargo build --release 2>&1 | tail -20

BIN=target/release/taurin
ls -la "$BIN"
echo "=== versiones glibc requeridas (máx debe ser <= 2.35) ==="
objdump -T "$BIN" | grep -oE "GLIBC_2\.[0-9]+" | sort -V | uniq | tail -3
echo "=== NEEDED principales ==="
objdump -p "$BIN" | grep NEEDED | grep -E "webkit|gtk-3|glib|soup|dav1d|c\.|m\." | head -10
echo "=== rpath ==="
readelf -d "$BIN" | grep -E "RPATH|RUNPATH"
echo "=== BUILD LINUX OK ==="
