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
# OPTIMIZACIÓN DEL BUNDLE (ambas plataformas, no solo libcef):
#   1. strip --strip-unneeded a TODOS los binarios, detectados por magia de
#      archivo: ELF (.so, .so.N y ejecutables sin extensión como
#      chrome-sandbox) y PE (.dll, .exe: bootstrap.exe, vk_swiftshader.dll…).
#      Las exportaciones dinámicas y el código ejecutable quedan intactos;
#      se tira la tabla de símbolos y los datos de depuración.
#   2. se descarta contenido dev-only que nunca entra en un release: los
#      headers de include/ (~3.5 MB), el wrapper C++ de libcef_dll/
#      (~2 MB), cmake/ y bazel/ (~0.1 MB) y *.lib (import-library de
#      compilación, no se carga en runtime). El layout Release/ + Resources/
#      queda completo, así que [runtime] cef_dir y el empaquetado del
#      release funcionan igual; solo echa de menos CEF_SDK_DIR al compilar
#      el runtime cef de taurin — para eso está --keep-sdk.
#   3. CREDITS.html (5.3 MB) se tira por defecto (no forma parte del
#      runtime); --keep-credits lo conserva.
#   4. --locales "es,en" filtra Resources/locales/ a esos idiomas (por
#      defecto se conservan todos: mvforge empaqueta el juego, no decide
#      el idioma del usuario).
#
# Uso:  scripts/make_cef_packages.sh [--keep-sdk] [--keep-credits]
#         [--locales "es,en"] <linux64_minimal.tar.bz2> <windows64_minimal.tar.bz2>
# (descárgalos de cef-builds y verifica los sha1 contra index.json antes)
set -euo pipefail

KEEP_SDK=0
KEEP_CREDITS=0
LOCALES=""
positional=()
while [ $# -gt 0 ]; do
  case "$1" in
    --keep-sdk) KEEP_SDK=1 ;;
    --keep-credits) KEEP_CREDITS=1 ;;
    --locales) LOCALES="${2:?--locales necesita una lista}"; shift ;;
    *) positional+=("$1") ;;
  esac
  shift
done
set -- "${positional[@]}"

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
WORK="$(mktemp -d)"
trap 'rm -rf "$WORK"' EXIT
mkdir -p "$PKG"

echo "== verificación sha1 contra cef-builds =="
sha1sum -c - <<<"$LINUX_SHA1  $LINUX_TARBALL"
sha1sum -c - <<<"$WINDOWS_SHA1  $WINDOWS_TARBALL"

command -v strip >/dev/null 2>&1 || { echo "ERROR: strip (binutils) no está disponible"; exit 1; }

# is_strippable_bin: magia de archivo (primeros 4 bytes): ELF (\x7fELF) o
# PE (MZ). strip falla limpio sobre lo que no aplica y no cuenta como
# stripped.
is_strippable_bin() {
  local magic
  read -r -n 4 magic <"$1" 2>/dev/null || return 1
  case "$magic" in
    $'\x7fELF'*) return 0 ;;
    MZ*) return 0 ;;
    *) return 1 ;;
  esac
}

# strip_all aplica strip --strip-unneeded a cada binario del árbol,
# incluyendo ejecutables sin extensión (chrome-sandbox, bootstrap…).
strip_all() {
  local root="$1" n=0 before after
  before=$(du -sb "$root" | cut -f1)
  while IFS= read -r -d '' f; do
    is_strippable_bin "$f" || continue
    if strip --strip-unneeded "$f" 2>/dev/null; then
      n=$((n+1))
    fi
  done < <(find "$root" -type f -print0)
  after=$(du -sb "$root" | cut -f1)
  echo "   $n binarios stripped: $(numfmt --to=iec "$before" 2>/dev/null || echo "$before") → $(numfmt --to=iec "$after" 2>/dev/null || echo "$after")"
}

# drop_dev_content elimina lo que nunca usa el release (ver cabecera);
# *.lib se tira también (import-library de compilación).
drop_dev_content() {
  local root="$1"
  if [ "$KEEP_SDK" -eq 0 ]; then
    rm -rf "$root/include" "$root/libcef_dll" "$root/cmake" "$root/bazel" \
           "$root"/BUILD.bazel "$root"/MODULE.bazel "$root"/WORKSPACE \
           "$root"/.bazelrc "$root"/.bazelversion "$root"/CMakeLists.txt
    find "$root" -name '*.lib' -delete
    echo "   dev-only eliminado: include/ libcef_dll/ cmake/ bazel/ *.lib"
  fi
  if [ "$KEEP_CREDITS" -eq 0 ]; then
    rm -f "$root/CREDITS.html"
    echo "   CREDITS.html eliminado (consérvalo con --keep-credits)"
  fi
}

# filter_locales reduce Resources/locales/ a los idiomas pedidos: un pak
# se conserva si su idioma (parte antes del _ o base exacta) está en la
# lista. Sin --locales no se toca nada.
filter_locales() {
  local root="$1" kept=0 dropped=0 f base lang
  [ -z "$LOCALES" ] && return 0
  local locales_dir="$root/Resources/locales"
  [ -d "$locales_dir" ] || return 0
  local want=",$(echo "$LOCALES" | tr -d ' '),"
  while IFS= read -r f; do
    base="$(basename "$f" .pak)"
    lang="${base%%_*}"
    if [[ "$want" == *",$lang,"* || "$want" == *",$base,"* ]]; then
      kept=$((kept+1))
    else
      rm -f "$f"
      dropped=$((dropped+1))
    fi
  done < <(find "$locales_dir" -name '*.pak')
  echo "   locales: quedan $kept pak, se eliminan $dropped"
}

# optimize_tarball: extrae, optimiza (strip universal + poda de dev-only +
# locales) y re-empaqueta con el mismo nombre de raíz y layout. El tar
# resultante es determinista (orden alfabético, owner 0/0); los modos de
# cada archivo son los del tarball original, que tar -x ya restauró en el
# filesystem — así chrome-sandbox conserva su bit ejecutable.
optimize_tarball() {
  local src="$1" stripped="$2"
  local dir="$WORK/$(basename "$src").d"
  echo "== optimizando $(basename "$src") =="
  mkdir -p "$dir"
  tar -xjf "$src" -C "$dir"
  local root
  root=$(ls -d "$dir"/*/ | head -1)
  strip_all "$root"
  drop_dev_content "$root"
  filter_locales "$root"
  (cd "$dir" && find "$(basename "${root%/}")" -print0 | LC_ALL=C sort -z |
    tar --null --no-recursion -T - --owner=0 --group=0 --numeric-owner \
        --format=posix -cf - |
    bzip2 -9 >"$stripped")
  rm -rf "$dir"
}

optimize_tarball "$LINUX_TARBALL" "${WORK}/l.tar.bz2"
optimize_tarball "$WINDOWS_TARBALL" "${WORK}/w.tar.bz2"

split_one() {
  src="$1" out="$2"
  echo "== $(basename "$src") → $out (trozos de $CHUNK) =="
  rm -f "$PKG/$out".part*
  split -b "$CHUNK" -d -a 2 "$src" "$PKG/$out.part"
  n=$(ls "$PKG/$out".part* | wc -l)
  echo "   $n trozos"
}
split_one "${WORK}/l.tar.bz2" "$LINUX_NAME"
split_one "${WORK}/w.tar.bz2" "$WINDOWS_NAME"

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
