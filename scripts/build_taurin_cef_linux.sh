#!/bin/bash
# build_taurin_cef_linux.sh — variante del runtime taurin con el runtime CEF
# de Tauri 3.0 (tauri-runtime-cef): el release lleva su propio Chromium en vez
# del WebKitGTK del sistema. El resultado se instala en
# third_party/taurin-bin/linux/taurin-cef (junto al wry, nunca lo reemplaza).
#
# Requisitos frente a build_taurin_linux.sh:
#   - el Cargo.toml de taurin declara la feature del runtime cef
#     (Tauri 3.0 / tauri-runtime-cef): tauri = { features = ["runtime-cef"] }
#   - para ENLAZAR hace falta la distribución CEF (cef-rs la descarga según
#     CEF_SDK_DIR); para empaquetar, el bundle cef se aporta con
#     [runtime] cef_dir (icudtl.dat, libcef.so, *.pak, locales/…).
# El mismo sysroot jammy y el mismo rpath $ORIGIN/lib (dav1d) del build wry;
# libcef se busca también en $ORIGIN (va junto al ejecutable).
set -e
cd "$(dirname "$0")/../third_party/taurin/src-tauri"
REPO_ROOT="$(cd ../.. && pwd)"
JAMMY=/home/z/my-project/work/jammy
if [ ! -d "$JAMMY/usr/lib/x86_64-linux-gnu" ]; then
  echo "ERROR: chroot jammy no encontrado en $JAMMY. Ejecuta scripts/rebuild_jammy.sh primero."
  exit 1
fi
if [ ! -x "$REPO_ROOT/../../scripts/jammy-cc" ]; then
  CC_WRAP="$(cd ../../.. && pwd)/scripts/jammy-cc"
  BIN_DIR="$(cd ../../.. && pwd)/scripts/jammy-bin"
else
  CC_WRAP="$REPO_ROOT/../../scripts/jammy-cc"
  BIN_DIR="$REPO_ROOT/../../scripts/jammy-bin"
fi

export PATH="$HOME/.cargo/bin:$PATH"
export PKG_CONFIG_SYSROOT_DIR=$JAMMY
export PKG_CONFIG_LIBDIR=$JAMMY/usr/lib/x86_64-linux-gnu/pkgconfig:$JAMMY/usr/share/pkgconfig:$JAMMY/usr/lib/pkgconfig:/usr/lib/x86_64-linux-gnu/pkgconfig:/usr/share/pkgconfig:/usr/lib/x86_64-linux-gnu/pkgconfig:/usr/share/pkgconfig:/usr/lib/pkgconfig
export CC="$CC_WRAP"
export CXX="$CC_WRAP"
export CFLAGS="--sysroot=$JAMMY"
export CXXFLAGS="--sysroot=$JAMMY"
export RUSTFLAGS="-C linker=$CC_WRAP -C link-self-contained=no -C link-arg=-Wl,--allow-shlib-undefined -C link-arg=-Wl,-rpath,\$ORIGIN:/\$ORIGIN/lib"
export CARGO_INCREMENTAL=0

echo "=== cargo build --release --features runtime-cef (sysroot jammy, glibc 2.35) ==="
cargo build --release --features runtime-cef 2>&1 | tail -20

BIN=target/release/taurin
ls -la "$BIN"
DEST="$(cd ../.. && pwd)/taurin-bin/linux/taurin-cef"
cp -f "$BIN" "$DEST"
chmod +x "$DEST"
echo "instalado en $DEST (mvforge lo localiza con runtime=cef)"
echo "=== BUILD TAURIN-CEF LINUX OK ==="
