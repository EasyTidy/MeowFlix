#!/usr/bin/env bash
# Fetches the pinned Windows libmpv build used by the Flutter shell.
#
# media_kit's bundled libmpv (2023-09-24) fails to initialize the TrueHD
# decoder on some Blu-ray remuxes; the newer mpv-dev build decodes them.
# The DLL is cached under dist/cache and verified by SHA-256.
#
# Usage:
#   scripts/fetch-libmpv.sh [output-path]
#   LIBMPV_ARCHIVE=/path/to/mpv-dev.7z scripts/fetch-libmpv.sh  # offline
#   LIBMPV_PROXY=http://127.0.0.1:10808 scripts/fetch-libmpv.sh  # proxy
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
OUT="${1:-$ROOT/dist/cache/libmpv-2.dll}"
ARCHIVE_URL="https://github.com/shinchiro/mpv-winbuild-cmake/releases/download/20261210/mpv-dev-x86_64-20261210-git-afd386480c.7z"
ARCHIVE_SHA="9f7cb0c52e4e1297aa5ab2e33fe59273b81646a8d93b9361042d8d4c875d3af5"
DLL_SHA="0cdea144d82472c0fa7b74e6184d30cbea123d2bcad9f4f8dec9bded4fccb62a"

sha_ok() { # sha_ok <sha256> <file>
  [ -f "$2" ] && printf '%s  %s\n' "$1" "$2" | sha256sum -c --status 2>/dev/null
}

CACHE_DIR="$(dirname "$OUT")"
mkdir -p "$CACHE_DIR"

if sha_ok "$DLL_SHA" "$OUT"; then
  echo "==> libmpv cached: $OUT"
  exit 0
fi

ARCHIVE="${LIBMPV_ARCHIVE:-$CACHE_DIR/mpv-dev-x86_64-20261210-git-afd386480c.7z}"
if ! sha_ok "$ARCHIVE_SHA" "$ARCHIVE"; then
  echo "==> downloading libmpv (mpv-dev 20261210)"
  curl_args=(-fL --retry 3 --retry-delay 2 -o "$ARCHIVE")
  if [ -n "${LIBMPV_PROXY:-}" ]; then
    curl_args+=(-x "$LIBMPV_PROXY")
  fi
  curl "${curl_args[@]}" "$ARCHIVE_URL"
  sha_ok "$ARCHIVE_SHA" "$ARCHIVE" || {
    echo "fetch-libmpv: archive SHA-256 mismatch: $ARCHIVE" >&2
    rm -f "$ARCHIVE"
    exit 1
  }
fi

SEVENZ=""
for candidate in ${SEVENZ:-} 7z 7zr 7za \
  "/c/Program Files/7-Zip/7z.exe" "/c/Program Files (x86)/7-Zip/7z.exe"; do
  [ -n "$candidate" ] || continue
  if command -v "$candidate" >/dev/null 2>&1 || [ -x "$candidate" ]; then
    SEVENZ="$candidate"
    break
  fi
done

tmp="$(mktemp -d "$CACHE_DIR/.libmpv-XXXXXX")"
trap 'rm -rf "$tmp"' EXIT
if [ -n "$SEVENZ" ]; then
  "$SEVENZ" x -y -o"$tmp" "$ARCHIVE" libmpv-2.dll >/dev/null
elif [ -x /c/Windows/System32/tar.exe ]; then
  # Windows 10+ bsdtar extracts 7z archives.
  /c/Windows/System32/tar.exe -xf "$ARCHIVE" -C "$tmp" libmpv-2.dll
else
  echo "fetch-libmpv: 7z/7zr or Windows tar is required to extract libmpv" >&2
  exit 1
fi
sha_ok "$DLL_SHA" "$tmp/libmpv-2.dll" || {
  echo "fetch-libmpv: libmpv-2.dll SHA-256 mismatch" >&2
  exit 1
}
mv -f "$tmp/libmpv-2.dll" "$OUT"
echo "==> libmpv ready: $OUT"
