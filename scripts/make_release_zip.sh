#!/bin/bash
# make_release_zip.sh — ensambla el zip de release AUTOCONTENIDO de mvforge
# (convención v0.11–v0.12, ver "Nota: estructura de los releases" en README.md).
#
# Uso (desde un checkout del tag):
#   scripts/make_release_zip.sh linux   <versión>   # → dist/mvforge-v<ver>-linux-amd64.zip
#   scripts/make_release_zip.sh windows <versión>   # → dist/mvforge-v<ver>-windows-amd64.zip
#
# Qué hace:
#   1. Compila mvforge + mvforge-gui con los flags de la CI
#      (-trimpath -ldflags "-s -w", CGO_ENABLED=0) y `internal/version`
#      estampado a <versión>.
#   2. Copia third_party/ COMPLETO del checkout (CEF, avifenc, 7zz, sfx,
#      squashfs, appimage, taurin-bin, audioconv con opusenc + partes ffmpeg
#      del HOST — sin las del otro SO).
#   3. Empaqueta todo bajo pkg-linux/ (o pkg-windows/) + README.md + LICENSE.
#
# Antes de publicar verifica que third_party/taurin-bin/<plat>/taurin[.exe]
# sea el build con aspect_keeper (ventana redimensionable):
#   strings third_party/taurin-bin/linux/taurin | grep -q 'taurin:aspect'
set -euo pipefail

PLAT="${1:?uso: make_release_zip.sh linux|windows <versión>}"
VER="${2:?uso: make_release_zip.sh linux|windows <versión>}"
case "$PLAT" in
  linux)   PKG=pkg-linux   EXE_SFX=""   GOOS=linux   FFMPEG_GLOB="ffmpeg.part*" ;;
  windows) PKG=pkg-windows EXE_SFX=".exe" GOOS=windows FFMPEG_GLOB="ffmpeg.exe.part*" ;;
  *) echo "plataforma desconocida: $PLAT (usar linux|windows)" >&2; exit 2 ;;
esac

REPO="$(cd "$(dirname "$0")/.." && pwd)"
STAGE="$(mktemp -d)/$PKG"
OUT="$REPO/dist/mvforge-v${VER}-${GOOS}-amd64.zip"
mkdir -p "$REPO/dist"

# --- 1. compilar binarios con la versión del release ---
cd "$REPO"
if grep -q "^const Version" internal/version/version.go; then
  sed -i.bak "s/^const Version = .*/const Version = \"$VER\"/" internal/version/version.go
  trap 'mv -f internal/version/version.go.bak internal/version/version.go 2>/dev/null || true' EXIT
fi
export CGO_ENABLED=0 GOFLAGS=-mod=vendor
if [ -z "${GOTOOLCHAIN:-}" ]; then export GOTOOLCHAIN=local; fi
echo "=== go build ($GOOS, flags CI, versión $VER) ==="
GOOS=$GOOS GOARCH=amd64 go build -trimpath -ldflags "-s -w" -o "$STAGE/mvforge$EXE_SFX" ./cmd/mvforge
GOOS=$GOOS GOARCH=amd64 go build -trimpath -ldflags "-s -w" -o "$STAGE/mvforge-gui$EXE_SFX" ./cmd/mvforge-gui

# --- verificación del runtime: aspect_keeper obligatorio ---
# (grep sin -q: con pipefail, -q cierra la tubería al primer match y
# strings muere con SIGPIPE, dando un falso negativo)
TAURIN="third_party/taurin-bin/$PLAT/taurin$EXE_SFX"
if [ -f "$TAURIN" ] && command -v strings >/dev/null; then
  if ! strings -a "$TAURIN" | grep 'taurin:aspect' >/dev/null; then
    echo "ERROR: $TAURIN no es el build con aspect_keeper (ventana redimensionable)." >&2
    echo "       El runtime oficial desde v0.16.3 lo exige — ver README.md (estructura de los releases)." >&2
    exit 3
  fi
  echo "OK: $TAURIN lleva aspect_keeper"
fi

# --- 2. third_party completo del checkout ---
echo "=== third_party/ ==="
mkdir -p "$STAGE/third_party"
for d in 7zz appimage avifenc cef sfx squashfs taurin-bin; do
  cp -r "$REPO/third_party/$d" "$STAGE/third_party/"
done
mkdir -p "$STAGE/third_party/audioconv"
cp "$REPO"/third_party/audioconv/opusenc* "$STAGE/third_party/audioconv/"
cp "$REPO"/third_party/audioconv/SHA256SUMS "$REPO"/third_party/audioconv/ffmpeg-LICENSE.txt \
   "$STAGE/third_party/audioconv/" 2>/dev/null || true
# solo las partes del HOST: las del otro SO son peso muerto en ese release
cp "$REPO"/third_party/audioconv/$FFMPEG_GLOB "$STAGE/third_party/audioconv/" 2>/dev/null || true

cp "$REPO/README.md" "$REPO/LICENSE" "$STAGE/" 2>/dev/null || cp "$REPO/README.md" "$STAGE/"

# permisos de ejecución (zip no conserva todos los modos de forma portable)
if [ "$PLAT" = linux ]; then
  chmod +x "$STAGE"/mvforge "$STAGE"/mvforge-gui \
           "$STAGE"/third_party/7zz/* "$STAGE"/third_party/avifenc/* \
           "$STAGE"/third_party/squashfs/* "$STAGE"/third_party/sfx/* \
           "$STAGE"/third_party/audioconv/opusenc \
           "$STAGE"/third_party/taurin-bin/linux/* 2>/dev/null || true
  find "$STAGE/third_party/taurin-bin" -name "*.dll" -exec chmod -x {} \; 2>/dev/null || true
fi

# --- 3. comprimir ---
echo "=== zip ==="
rm -f "$OUT"
python3 - "$OUT" "$(dirname "$STAGE")" "$PKG" <<'EOF'
import os, sys, zipfile
out, parent, pkg = sys.argv[1], sys.argv[2], sys.argv[3]
stage = os.path.join(parent, pkg)
n = 0
with zipfile.ZipFile(out, "w", zipfile.ZIP_DEFLATED, compresslevel=6) as z:
    for root, dirs, files in os.walk(stage):
        dirs.sort()
        for f in sorted(files):
            p = os.path.join(root, f)
            z.write(p, os.path.relpath(p, parent))
            n += 1
print(f"{out}: {os.path.getsize(out)/1e6:.1f} MB, {n} archivos")
EOF

# SHA-256 para la tabla de las notas del release
if command -v sha256sum >/dev/null; then
  echo "SHA-256: $(sha256sum "$OUT" | cut -d' ' -f1)"
fi
rm -rf "$(dirname "$STAGE")"
