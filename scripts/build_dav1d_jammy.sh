#!/bin/bash
# build_dav1d_jammy.sh — compila dav1d 1.5.1 contra el sysroot jammy
# (glibc 2.35) y deja libdav1d.so.7 lista para venderse junto a taurin.
set -e
J=/home/z/my-project/work/jammy
ARCH=x86_64-linux-gnu
SRC=/home/z/my-project/work/dav1d-src/dav1d-1.5.1
BUILD=/home/z/my-project/work/dav1d-src/build
OUT=/home/z/my-project/work/dav1d-out
CCW=/home/z/my-project/work/mvforge/scripts/jammy-cc

export PKG_CONFIG_SYSROOT_DIR=$J
export PKG_CONFIG_LIBDIR=$J/usr/lib/$ARCH/pkgconfig:$J/usr/share/pkgconfig:$J/usr/lib/pkgconfig
export CC="$CCW" CXX="$CCW"
export CFLAGS="--sysroot=$J" CXXFLAGS="--sysroot=$J"
mkdir -p /home/z/my-project/work/nasm-bin
ln -sf "$J/usr/bin/nasm" /home/z/my-project/work/nasm-bin/nasm
export PATH="/home/z/my-project/work/nasm-bin:$PATH"   # solo nasm de jammy (glibc 2.35)

meson setup "$BUILD" "$SRC" \
  --buildtype=release \
  --default-library=shared \
  -Denable_tools=false -Denable_tests=false \
  -Dprefix=/usr 2>&1 | tail -3
ninja -C "$BUILD" -j2 2>&1 | tail -2
mkdir -p "$OUT"
cp -L "$BUILD/src/libdav1d.so.7.0.9" "$OUT/libdav1d.so.7" 2>/dev/null \
  || cp -L "$(ls "$BUILD"/src/libdav1d.so.7* | head -1)" "$OUT/libdav1d.so.7"
echo "=== glibc requerido por la nueva libdav1d ==="
objdump -T "$OUT/libdav1d.so.7" | grep -oE "GLIBC_2\.[0-9]+" | sort -V | uniq | tail -3
ls -la "$OUT"
echo DAV1D_OK
