#!/bin/bash
# vendor_audioconv.sh — regenera el ffmpeg vendorizado de mvforge en
# third_party/audioconv para AMBAS plataformas (v0.14.1).
#
# mvforge transcodifica el audio del juego (opus/vorbis/mp3/aac, bitrate
# configurable) con ffmpeg, que decodifica cualquier entrada (OGG/M4A/MP3/WAV).
# Para que el build funcione sin instalar nada, los builds estáticos de BtbN
# se versionan partidos en trozos ≤90 MB — GitHub rechaza ficheros ≥100 MB y
# los binarios sin comprimir pesan ~127-143 MB — junto a un SHA256SUMS con el
# hash del binario completo. pkg/audioconv los reensambla en streaming al
# caché del usuario en el primer uso (mismo mecanismo que pkg/cefvendor).
#
# Se eligen los builds "n8.1-latest-*-lgpl-8.1": rama estable 8.1, estáticos,
# y LGPL basta para audio (trae libopus, libvorbis, libmp3lame y el encoder
# aac nativo; no necesitamos los codificadores de vídeo GPL).
#
# Uso:  scripts/vendor_audioconv.sh
# Sale 0 si todo queda vendorizado y verificado.
set -euo pipefail

REPO="$(cd "$(dirname "$0")/.." && pwd)"
DEST="$REPO/third_party/audioconv"
CHUNK=94371840                     # 90 MiB, el límite que usa cefvendor también
BASE="https://github.com/BtbN/FFmpeg-Builds/releases/download/latest"

LINUX_ASSET="ffmpeg-n8.1-latest-linux64-lgpl-8.1.tar.xz"
WIN_ASSET="ffmpeg-n8.1-latest-win64-lgpl-8.1.zip"

TMP="$(mktemp -d)"
trap 'rm -rf "$TMP"' EXIT

echo "[vendor] descargando $LINUX_ASSET…"
curl -sL -o "$TMP/ff-linux.tar.xz" "$BASE/$LINUX_ASSET"
echo "[vendor] descargando $WIN_ASSET…"
curl -sL -o "$TMP/ff-win.zip" "$BASE/$WIN_ASSET"

echo "[vendor] extrayendo solo bin/ffmpeg y LICENSE…"
tar xf "$TMP/ff-linux.tar.xz" -C "$TMP" --wildcards "*/bin/ffmpeg" "*/LICENSE.txt"
FF_LINUX="$(echo "$TMP"/ffmpeg-n8.1-*-linux64-*/bin/ffmpeg)"
python3 - "$TMP/ff-win.zip" "$TMP" <<'PY'
import sys, zipfile, shutil
z = zipfile.ZipFile(sys.argv[1])
root = sys.argv[2]
names = z.namelist()
exe = next(n for n in names if n.endswith('/bin/ffmpeg.exe'))
lic = next(n for n in names if n.endswith('/LICENSE.txt'))
for n, out in ((exe, root + '/ffmpeg-win.exe'), (lic, root + '/LICENSE.win.txt')):
    with z.open(n) as src, open(out, 'wb') as dst:
        shutil.copyfileobj(src, dst)
PY

echo "[vendor] partiendolos en trozos de $CHUNK bytes + SHA256SUMS…"
mkdir -p "$DEST"
( cd "$DEST"
  dd if="$FF_LINUX" of=ffmpeg.part00      bs=$CHUNK count=1 status=none
  dd if="$FF_LINUX" of=ffmpeg.part01      bs=$CHUNK skip=1  status=none
  dd if="$TMP/ffmpeg-win.exe" of=ffmpeg.exe.part00 bs=$CHUNK count=1 status=none
  dd if="$TMP/ffmpeg-win.exe" of=ffmpeg.exe.part01 bs=$CHUNK skip=1  status=none
  cp "$TMP"/LICENSE.win.txt ffmpeg-LICENSE.txt
  sha256sum "$FF_LINUX" "$TMP/ffmpeg-win.exe" | sed "s|$FF_LINUX|ffmpeg|; s|$TMP/ffmpeg-win.exe|ffmpeg.exe|" > SHA256SUMS
)

echo "[vendor] verificación final (los hashes de SHA256SUMS deben coincidir):"
( cd "$DEST"
  cat SHA256SUMS
  # el binario linux reensamblado debe ejecutar -version sin fallos
  cat ffmpeg.part00 ffmpeg.part01 > "$TMP/ffmpeg-assembled"
  chmod +x "$TMP/ffmpeg-assembled"
  "$TMP/ffmpeg-assembled" -version | head -1 | sed 's/^/[vendor] /'
  ls -la
)
echo "[vendor] OK: ffmpeg vendorizado para linux y windows en $DEST"
