#!/usr/bin/env bash
# Build the Raspberry Pi update bundle (used by GitHub Actions and locally).
#
#   scripts/package-pi.sh [out-dir]     -> out-dir/rodentcam-pi-arm64.tar.gz
#                                          out-dir/rodentcam-pi-arm64.tar.gz.sha256
#
# The bundle holds everything a unit needs besides the OS: the console
# binary, the mode switch, its systemd units, the AudioMoth udev rule, the
# updater itself, and install.sh, which rodentcam-update runs as root on the Pi.
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
OUT="${1:-$ROOT/dist}"
VERSION="${RODENTCAM_VERSION:-$(git -C "$ROOT" rev-parse --short=12 HEAD)$(git -C "$ROOT" diff --quiet || echo -dirty)}"
STAGE="$(mktemp -d)"
trap 'rm -rf "$STAGE"' EXIT
B="$STAGE/rodentcam-pi"
mkdir -p "$B/bin" "$B/systemd" "$B/udev" "$OUT"

echo "Building rodentcam-web $VERSION for linux/arm64..."
(cd "$ROOT/camera_web" && CGO_ENABLED=0 GOOS=linux GOARCH=arm64 \
  go build -trimpath -ldflags="-s -w" -o "$B/bin/rodentcam-web" .)

install -m 0755 "$ROOT/scripts/rodentcam-mode" "$B/bin/rodentcam-mode"
install -m 0755 "$ROOT/scripts/pi-update/rodentcam-update" "$B/bin/rodentcam-update"
install -m 0755 "$ROOT/scripts/pi-update/install.sh" "$B/install.sh"
install -m 0644 "$ROOT"/camera_web/deploy/mode/*.service "$ROOT"/camera_web/deploy/mode/*.path "$B/systemd/"
install -m 0644 "$ROOT"/scripts/pi-update/rodentcam-update.service "$ROOT"/scripts/pi-update/rodentcam-update.timer "$B/systemd/"
cat > "$B/udev/99-audiomoth.rules" <<'EOF'
SUBSYSTEM=="hidraw", ATTRS{idVendor}=="16d0", ATTRS{idProduct}=="06f3", MODE="0660", GROUP="plugdev"
SUBSYSTEM=="hidraw", ATTRS{idVendor}=="10c4", ATTRS{idProduct}=="0002", MODE="0660", GROUP="plugdev"
EOF
echo "$VERSION" > "$B/VERSION"
echo "${RODENTCAM_CRITICAL:-0}" > "$B/CRITICAL"

TAR="$OUT/rodentcam-pi-arm64.tar.gz"
tar -C "$STAGE" -czf "$TAR" rodentcam-pi
(cd "$OUT" && shasum -a 256 "$(basename "$TAR")" 2>/dev/null || sha256sum "$(basename "$TAR")") | awk '{print $1}' > "$TAR.sha256"
echo "$VERSION" > "$OUT/VERSION"
echo "${RODENTCAM_CRITICAL:-0}" > "$OUT/CRITICAL"
echo "Bundle: $TAR ($(du -h "$TAR" | cut -f1)), sha256 $(cat "$TAR.sha256")"
