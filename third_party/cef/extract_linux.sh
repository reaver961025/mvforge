#!/bin/bash
# extract_linux.sh — reensambla y extrae la distribución CEF vendorizada
# (third_party/cef/packages) en third_party/cef/linux64 con el layout oficial
# (Release/, Resources/, include/, libcef_dll/, cmake/…). Uso manual: mvforge
# ya lo hace automáticamente (pkg/cefvendor) al construir con runtime=cef.
set -euo pipefail
HERE="$(cd "$(dirname "$0")" && pwd)"
PKG="$HERE/packages"
OUT="$HERE/linux64"
TMP="$OUT.partial"

for p0 in "$PKG"/cef_binary_*_linux64_minimal.tar.bz2.part00; do
  [ -e "$p0" ] || { echo "ERROR: no hay paquetes CEF linux64 en $PKG"; exit 1; }
  base="${p0%.part00}"
  echo "== $base =="
  rm -rf "$TMP"
  mkdir -p "$TMP"
  cat "$base".part* | tar -xjf - -C "$TMP"
  if command -v sha256sum >/dev/null; then
    expected=$(awk -v b="$(basename "$base")" '$2 ~ "*"b"$" || $2 == b {print $1}' "$PKG/SHA256SUMS" 2>/dev/null || true)
    if [ -n "$expected" ]; then
      actual=$(cat "$base".part* | sha256sum | awk '{print $1}')
      [ "$actual" = "$expected" ] || { echo "ERROR: sha256 no coincide ($actual ≠ $expected)"; exit 1; }
      echo "   sha256 OK"
    fi
  fi
  rm -rf "$OUT"
  mv "$TMP" "$OUT"
  echo "   extraído en $OUT"
done
echo "CEF linux64 listo: $OUT"
