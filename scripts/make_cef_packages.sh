#!/bin/bash
# make_cef_packages.sh — vendoriza la distribución binaria de CEF en
# third_party/cef/packages para que `mvforge build -runtime cef` funcione
# sin compilar nada y sin [runtime] cef_dir.
#
# Los tarballs oficiales de https://cef-builds.spotifycdn.com superan el
# límite de 100 MB por archivo de GitHub, así que se versionan partidos en
# trozos de 90 MB (.partNN) con un SHA256SUMS del tarball completo.
# pkg/cefvendor los reensambla y extrae en streaming al caché del usuario.
#
# Uso:  scripts/make_cef_packages.sh <linux64_minimal.tar.bz2> <windows64_minimal.tar.bz2>
# (descárgalos de cef-builds y verifica los sha1 contra index.json antes)
set -euo pipefail

LINUX_TARBALL="${1:?falta el tarball linux64 minimal}"
WINDOWS_TARBALL="${2:?falta el tarball windows64 minimal}"

# canal stable de cef-builds vendorizado ahora (Chromium más moderno con
# binarios de Linux que enlazan contra glibc ≤ 2.35 → Ubuntu 22.04+;
# AVIF/dav1d incluido de serie en ambos).
CEF_VERSION="158.0.7+g8900448+chromium-158.0.8127.108"
LINUX_SHA1="8254a68ce46a6eff19c76ad964dcab5f5d50b02d"
WINDOWS_SHA1="2b5634cb982bdac9463a161e009240fcb2601726"
CHUNK=90M

# el nombre vendorizado SIEMPRE es el oficial de cef-builds: pkg/cefvendor
# descubre los paquetes con el glob cef_binary_*_<plat>_minimal.tar.bz2.part*
LINUX_NAME="cef_binary_${CEF_VERSION}_linux64_minimal.tar.bz2"
WINDOWS_NAME="cef_binary_${CEF_VERSION}_windows64_minimal.tar.bz2"

REPO="$(cd "$(dirname "$0")/.." && pwd)"
PKG="$REPO/third_party/cef/packages"
mkdir -p "$PKG"

echo "== verificación sha1 contra cef-builds =="
sha1sum -c - <<<"$LINUX_SHA1  $LINUX_TARBALL"
sha1sum -c - <<<"$WINDOWS_SHA1  $WINDOWS_TARBALL"

split_one() {
  src="$1" out="$2"
  echo "== $(basename "$src") → $out (trozos de $CHUNK) =="
  rm -f "$PKG/$out".part*
  split -b "$CHUNK" -d -a 2 "$src" "$PKG/$out.part"
  n=$(ls "$PKG/$out".part* | wc -l)
  echo "   $n trozos"
}
split_one "$LINUX_TARBALL" "$LINUX_NAME"
split_one "$WINDOWS_TARBALL" "$WINDOWS_NAME"

echo "== SHA256SUMS (del tarball completo reensamblado) =="
(
  cd "$PKG"
  : > SHA256SUMS
  for p0 in *.part00; do
    [ -e "$p0" ] || continue
    base="${p0%.part00}"
    cat "$base".part* | sha256sum | sed "s|-|$base|" >> SHA256SUMS
  done
  cat SHA256SUMS
)

echo "== resumen =="
du -sh "$PKG"
echo "Paquetes CEF vendorizados en $PKG"
echo "mvforge los extrae automáticamente (pkg/cefvendor) al construir con runtime=cef."
