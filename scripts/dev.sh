#!/usr/bin/env bash
# Build and run an isolated local development deployment.
#
# Everything stays under dist/local and uses the MeowFlixDev identity: its own
# settings port (18197), data folder (%LOCALAPPDATA%\MeowFlixDev), shortcut /
# service / autostart names and dev icon. The installed MeowFlix release is
# never touched.
#
# Usage:
#   scripts/dev.sh              # build the daemon; build the Flutter shell if missing
#   scripts/dev.sh --ui         # rebuild the Flutter shell as well
#   scripts/dev.sh --no-ui      # only rebuild the daemon
#   scripts/dev.sh --build-only # build, do not launch
#
# The Flutter shell is built with the dev app icon; the tracked app_icon.ico is
# restored afterwards even when the build fails.
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
VERSION="${VERSION:-v0.0.0-local}"
DEST="$ROOT/dist/local"
CFG="$DEST/meowflix-dev.yaml"
UI_DIR="$DEST/ui-$VERSION"
ICON="$ROOT/app/windows/runner/resources/app_icon.ico"
DEV_ICON="$ROOT/internal/tray/icons/dev.ico"

build_only=0
force_ui=0
no_ui=0
for arg in "$@"; do
  case "$arg" in
    --ui) force_ui=1 ;;
    --no-ui) no_ui=1 ;;
    --build-only) build_only=1 ;;
    *) echo "usage: scripts/dev.sh [--ui|--no-ui|--build-only]" >&2; exit 2 ;;
  esac
done

mkdir -p "$DEST"

echo "==> daemon $VERSION"
COMMIT="$(git -C "$ROOT" rev-parse --short HEAD 2>/dev/null || echo local)"
BUILD_DATE="$(date -u +%Y-%m-%dT%H:%M:%SZ)"
LDFLAGS="-s -w -X main.version=$VERSION -X main.commit=$COMMIT -X main.buildDate=$BUILD_DATE"
# Optional: embed the public Client ID of the bundled Trakt application.
if [ -n "${TRAKT_CLIENT_ID:-}" ]; then
  LDFLAGS="$LDFLAGS -X github.com/EasyTidy/MeowFlix/internal/trakt.DefaultClientID=${TRAKT_CLIENT_ID}"
fiif [ -n "${TMDB_PROXY_URL:-}" ]; then
  LDFLAGS="$LDFLAGS -X github.com/EasyTidy/MeowFlix/pkg/tmdbproxy.DefaultURL=${TMDB_PROXY_URL}"
fi
# GUI subsystem: shortcut/double-click starts must never open a console window.
if [ "$(go env GOOS)" = "windows" ]; then
  LDFLAGS="$LDFLAGS -H=windowsgui"
fi
(cd "$ROOT" && go build -trimpath \
  -ldflags "$LDFLAGS" \
  -o "$DEST/meowflix.exe" ./cmd/meowflix)

build_ui=0
if [ "$force_ui" = "1" ]; then
  build_ui=1
elif [ "$no_ui" = "0" ] && [ ! -x "$UI_DIR/meowflix_ui.exe" ]; then
  build_ui=1
fi

if [ "$build_ui" = "1" ]; then
  echo "==> Flutter shell (dev icon)"
  icon_backup="$(mktemp)"
  cp "$ICON" "$icon_backup"
  trap 'cp "$icon_backup" "$ICON"; rm -f "$icon_backup"' EXIT
  cp "$DEV_ICON" "$ICON"
  (cd "$ROOT/app" && flutter build windows --release)
  cp "$icon_backup" "$ICON"
  rm -f "$icon_backup"
  trap - EXIT
  mkdir -p "$UI_DIR"
  cp -R "$ROOT/app/build/windows/x64/runner/Release/." "$UI_DIR/"
  # Newer libmpv for TrueHD audio decoding (see scripts/fetch-libmpv.sh).
  "$ROOT/scripts/fetch-libmpv.sh" "$DEST/cache/libmpv-2.dll"
  cp -f "$DEST/cache/libmpv-2.dll" "$UI_DIR/libmpv-2.dll"
fi

if [ ! -f "$CFG" ]; then
  cp "$ROOT/configs/meowflix.dev.yaml" "$CFG"
fi

echo "==> config: $CFG"
echo "==> ui:     $UI_DIR"
echo "==> data:   %LOCALAPPDATA%\\MeowFlixDev"
if [ "$build_only" = "1" ]; then
  echo "==> build only"
  exit 0
fi
echo "==> starting (Ctrl+C to stop)"
exec "$DEST/meowflix.exe" -settings -config "$CFG"
