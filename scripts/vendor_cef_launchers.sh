#!/bin/bash
# vendor_cef_launchers.sh — descarga de cef-builds los lanzadores CEF oficiales
# precompilados (cefsimple linux / cefclient windows) y los instala como
# taurin-cef / taurin-cef.exe en third_party/taurin-bin. No compila nada:
# los binarios vienen ya construidos del canal stable del proyecto CEF.
#
# Se verifican el sha1 y el tamaño de cada tarball contra index.json.
# Si ya existen los lanzadores y --force no se pasa, no se descarga nada.
set -euo pipefail
HERE="$(cd "$(dirname "$0")/.." && pwd)"
BIN="$HERE/third_party/taurin-bin"
TMP="$(mktemp -d)"
trap 'rm -rf "$TMP"' EXIT

CEF_VERSION="158.0.7+g8900448+chromium-158.0.8127.108"
BASE_URL="https://cef-builds.spotifycdn.com"
FORCE=0
[ "${1:-}" = "--force" ] && FORCE=1

fetch_index() { # imprime "sha1 size" del archivo indicado
  curl -s "$BASE_URL/index.json" | python3 -c '
import json,sys
plat, kind, cef = sys.argv[1], sys.argv[2], sys.argv[3]
idx = json.load(sys.stdin)
for v in idx[plat]["versions"]:
    if v["cef_version"] == cef:
        for f in v["files"]:
            if f["type"] == kind:
                print(f["sha1"], f["size"])
                break
' "$1" "$2" "$CEF_VERSION"
}

fetch_tar() { # plat kind out
  local plat="$1" kind="$2" out="$3"
  read -r SHA1 SIZE < <(fetch_index "$plat" "$kind")
  [ -n "$SHA1" ] || { echo "ERROR: $plat/$kind no está en index.json"; exit 1; }
  local name="cef_binary_${CEF_VERSION//+/%2B}_${plat}_${kind}.tar.bz2"
  echo "== $plat/$kind ($SIZE bytes, sha1 ${SHA1:0:12}…)"
  curl -sL -o "$out" "$BASE_URL/$name"
  local got_sha1 got_size
  got_sha1=$(sha1sum "$out" | cut -d" " -f1)
  got_size=$(stat -c%s "$out")
  [ "$got_sha1" = "$SHA1" ] || { echo "ERROR: sha1 de $name no coincide ($got_sha1)"; exit 1; }
  [ "$got_size" = "$SIZE" ] || { echo "ERROR: tamaño de $name no coincide ($got_size)"; exit 1; }
}

need() { [ "$FORCE" = 1 ] || [ ! -f "$1" ]; }

if need "$BIN/linux/taurin-cef"; then
  fetch_tar linux64 client "$TMP/linux.tar.bz2"
  tar xjf "$TMP/linux.tar.bz2" -C "$TMP" --strip-components=2 --wildcards "*/Release/cefsimple"
  install -m 0755 "$TMP/cefsimple" "$BIN/linux/taurin-cef"
  echo "taurin-cef linux: $(stat -c%s "$BIN/linux/taurin-cef") bytes (cefsimple)"
else
  echo "taurin-cef linux ya presente (usa --force para re-descargar)"
fi
rm -f "$TMP/linux.tar.bz2"

if need "$BIN/windows/taurin-cef.exe"; then
  fetch_tar windows64 client "$TMP/windows.tar.bz2"
  tar xjf "$TMP/windows.tar.bz2" -C "$TMP" --strip-components=2 --wildcards "*/Release/cefclient.exe"
  install -m 0644 "$TMP/cefclient.exe" "$BIN/windows/taurin-cef.exe"
  echo "taurin-cef.exe windows: $(stat -c%s "$BIN/windows/taurin-cef.exe") bytes (cefclient)"
else
  echo "taurin-cef.exe windows ya presente (usa --force para re-descargar)"
fi

echo "runtime cef listo (taurin-bin), sin compilar nada."
