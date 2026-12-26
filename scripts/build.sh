#!/usr/bin/env bash
# Cross-platform build for the meowflix daemon.
#
# Usage:
#   scripts/build.sh                 # build for the host platform
#   scripts/build.sh all             # build for windows/linux/darwin (amd64+arm64)
#   GOOS=windows GOARCH=amd64 scripts/build.sh   # build a single explicit target
#   HEADLESS=1 scripts/build.sh      # build without the Flutter desktop shell
#                                    # (output: meowflix-<goos>-<goarch>-headless)
#
# Output binaries land in dist/.
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$ROOT"

PKG="./cmd/meowflix"
OUT_DIR="dist"
mkdir -p "$OUT_DIR"

VERSION="${VERSION:-$(git describe --tags --always --dirty 2>/dev/null || echo dev)}"
COMMIT="${COMMIT:-$(git rev-parse --short HEAD 2>/dev/null || echo none)}"
BUILD_DATE="${BUILD_DATE:-$(date -u +%Y-%m-%dT%H:%M:%SZ)}"

LDFLAGS="-s -w \
  -X main.version=${VERSION} \
  -X main.commit=${COMMIT} \
  -X main.buildDate=${BUILD_DATE}"

# Optional: embed the Ed25519 public key that signs SHA256SUMS.txt, so update
# packages are verified against something other than the mirror serving them.
if [ -n "${UPDATE_PUBLIC_KEY:-}" ]; then
  LDFLAGS="$LDFLAGS -X github.com/EasyTidy/MeowFlix/internal/update.TrustedPublicKeyHex=${UPDATE_PUBLIC_KEY}"
fi

# Optional: embed the public Client ID of the bundled Trakt application
# (never a secret). Without it users can still enter a custom Client ID in
# settings.
if [ -n "${TRAKT_CLIENT_ID:-}" ]; then
  LDFLAGS="$LDFLAGS -X github.com/EasyTidy/MeowFlix/internal/trakt.DefaultClientID=${TRAKT_CLIENT_ID}"
fi

# Optional: embed the built-in authenticated TMDB proxy base URL (e.g.
# https://tmdb.example.net/3). The URL alone is not a credential: the client
# obtains short-lived tokens from the Worker.
if [ -n "${TMDB_PROXY_URL:-}" ]; then
  LDFLAGS="$LDFLAGS -X github.com/EasyTidy/MeowFlix/pkg/tmdbproxy.DefaultURL=${TMDB_PROXY_URL}"
fi

TAGS=""
OUT_SUFFIX=""
if [ "${HEADLESS:-0}" = "1" ]; then
  TAGS="headless"
  OUT_SUFFIX="-headless"
fi

build_one() {
  local goos="$1" goarch="$2"
  local ext=""
  [ "$goos" = "windows" ] && ext=".exe"
  local out="${OUT_DIR}/meowflix-${goos}-${goarch}${OUT_SUFFIX}${ext}"
  local ldflags="$LDFLAGS"
  # GUI subsystem: daemon/settings/window must never allocate a console.
  if [ "$goos" = "windows" ]; then ldflags="$LDFLAGS -H=windowsgui"; fi
  local build_flags=(-trimpath -ldflags "$ldflags" -o "$out" "$PKG")
  if [ -n "$TAGS" ]; then build_flags=(-tags "$TAGS" "${build_flags[@]}"); fi
  echo "==> building ${out} (version=${VERSION}${TAGS:+, tags=${TAGS}})"
  GOOS="$goos" GOARCH="$goarch" CGO_ENABLED=0 \
    go build "${build_flags[@]}"
}

case "${1:-host}" in
  all)
    build_one windows amd64
    build_one windows arm64
    build_one linux   amd64
    build_one linux   arm64
    build_one darwin  amd64
    build_one darwin  arm64
    ;;
  host)
    build_one "$(go env GOOS)" "$(go env GOARCH)"
    ;;
  *)
    # Respect explicitly exported GOOS/GOARCH for a single custom target.
    build_one "$(go env GOOS)" "$(go env GOARCH)"
    ;;
esac

echo "==> done. artifacts in ${OUT_DIR}/"
ls -la "$OUT_DIR"
