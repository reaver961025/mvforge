#!/bin/bash
# build_sfx.sh — Compila 7zS2.sfx (módulo SFX instalador de 7-Zip) desde el
# LZMA SDK oficial con mingw-w64. Salida: third_party/sfx/7zS2.sfx
set -e
SDK="${LZMA_SDK:-/home/z/my-project/work/lzma-sdk}"
OUT="${1:-/home/z/my-project/work/mvforge/third_party/sfx}"
MINGW="${MINGW_DIR:-/home/z/my-project/work/mingw}"
CC="$MINGW/usr/bin/x86_64-w64-mingw32-gcc-14-posix"
RC="$MINGW/usr/bin/x86_64-w64-mingw32-windres"
LDLP="$MINGW/usr/lib/x86_64-linux-gnu"

mkdir -p "$OUT" /tmp/sfxbuild
cd "$SDK/C/Util/SfxSetup"
OBJS=""
for f in SfxSetup Precomp; do
  "$CC" -O1 -DZ7_EXTRACT_ONLY -DUNICODE -D_UNICODE \
    -I"$SDK/C" -I. -c "$f.c" -o "/tmp/sfxbuild/$f.o"
  OBJS="$OBJS /tmp/sfxbuild/$f.o"
done
for f in 7zAlloc 7zArcIn 7zBuf 7zBuf2 7zFile 7zDec 7zStream \
         Bcj2 Bra Bra86 BraIA64 CpuArch Delta DllSecur \
         Lzma2Dec LzmaDec 7zCrc 7zCrcOpt; do
  "$CC" -O1 -DZ7_EXTRACT_ONLY -I"$SDK/C" -c "$SDK/C/$f.c" -o "/tmp/sfxbuild/$f.o"
  OBJS="$OBJS /tmp/sfxbuild/$f.o"
done
LD_LIBRARY_PATH="$LDLP" "$RC" resource.rc -O coff -o /tmp/sfxbuild/resource.o
LD_LIBRARY_PATH="$LDLP" "$CC" -mwindows -o "$OUT/7zS2.sfx" $OBJS /tmp/sfxbuild/resource.o \
  -lcomctl32 -luser32 -lkernel32 -lgdi32
ls -la "$OUT/7zS2.sfx"
file "$OUT/7zS2.sfx" | head -1
echo "SFX OK"
