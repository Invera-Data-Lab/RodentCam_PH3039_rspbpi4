#!/usr/bin/env bash
set -euo pipefail

# Installs MediaMTX (ARM64) and rodentcam-web as systemd services on Raspberry Pi 4.
# Usage (on the Pi): sudo ./install_on_pi.sh [PI_USER]

if [[ "${EUID}" -ne 0 ]]; then
  echo "Please run with sudo: sudo $0"
  exit 1
fi

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
PI_USER="${1:-${SUDO_USER:-rodentcam}}"
ARCH="$(uname -m)"

case "${ARCH}" in
  aarch64|arm64) MTX_ARCH="linux_arm64" ;;
  armv7l)        MTX_ARCH="linux_armv7" ;;
  *)
    echo "Unsupported architecture: ${ARCH}"
    exit 1
    ;;
esac

echo "[1/4] Checking MediaMTX installation (${MTX_ARCH})..."
if [[ ! -x /usr/local/bin/mediamtx ]]; then
  echo "      Resolving latest MediaMTX release (avoiding api.github.com 403 rate limits)..."
  FINAL_URL="$(curl -fsSLI -o /dev/null -w '%{url_effective}' https://github.com/bluenviron/mediamtx/releases/latest 2>/dev/null || true)"
  MTX_TAG="${FINAL_URL##*/}"
  if [[ ! "${MTX_TAG}" =~ ^v[0-9]+\.[0-9]+\.[0-9]+$ ]]; then
    MTX_TAG="v1.22.1"
    echo "      Falling back to pinned MediaMTX release ${MTX_TAG}."
  fi
  MTX_URL="https://github.com/bluenviron/mediamtx/releases/download/${MTX_TAG}/mediamtx_${MTX_TAG}_${MTX_ARCH}.tar.gz"
  TMP_DIR="$(mktemp -d)"
  trap 'rm -rf "${TMP_DIR}"' EXIT
  echo "      Downloading ${MTX_URL}..."
  curl -fsSL --retry 3 "${MTX_URL}" -o "${TMP_DIR}/mediamtx.tar.gz"
  tar -xzf "${TMP_DIR}/mediamtx.tar.gz" -C "${TMP_DIR}"
  install -m 0755 "${TMP_DIR}/mediamtx" /usr/local/bin/mediamtx
  echo "      Installed /usr/local/bin/mediamtx (${MTX_TAG}, $(du -h /usr/local/bin/mediamtx | awk '{print $1}'))"
else
  echo "      /usr/local/bin/mediamtx already installed."
fi

echo "[2/4] Installing configuration, I2C/USB/AudioMoth permissions & data directories..."
install -d -m 0755 /etc/mediamtx
install -m 0644 "${SCRIPT_DIR}/mediamtx.yml" /etc/mediamtx/mediamtx.yml
install -d -o "${PI_USER}" -g "${PI_USER}" -m 0755 /var/lib/rodentcam /var/lib/rodentcam/recordings /var/lib/rodentcam/audiomoth
if command -v raspi-config >/dev/null 2>&1; then
  raspi-config nonint do_i2c 0 2>/dev/null || true
fi
modprobe i2c-dev 2>/dev/null || true
usermod -aG i2c,dialout,plugdev,audio "${PI_USER}" 2>/dev/null || true

# Allow non-root HID access to Open Acoustic Devices AudioMoth (16d0:06f3)
cat <<'EOF' > /etc/udev/rules.d/99-audiomoth.rules
SUBSYSTEM=="hidraw", ATTRS{idVendor}=="16d0", ATTRS{idProduct}=="06f3", MODE="0660", GROUP="plugdev"
SUBSYSTEM=="hidraw", ATTRS{idVendor}=="10c4", ATTRS{idProduct}=="0002", MODE="0660", GROUP="plugdev"
EOF
udevadm control --reload-rules 2>/dev/null || true
udevadm trigger --subsystem-match=hidraw 2>/dev/null || true

if [[ -f "${SCRIPT_DIR}/rodentcam-web" ]]; then
  echo "[3/4] Installing rodentcam-web binary..."
  systemctl stop rodentcam-web.service 2>/dev/null || true
  install -m 0755 "${SCRIPT_DIR}/rodentcam-web" /usr/local/bin/rodentcam-web
else
  echo "ERROR: rodentcam-web binary not found in ${SCRIPT_DIR}."
  echo "Build it first or run deploy_to_pi.sh from your computer."
  exit 1
fi

echo "[4/4] Installing and starting systemd services (User=${PI_USER})..."
sed "s/User=rodentcam/User=${PI_USER}/g; s/Group=rodentcam/Group=${PI_USER}/g" \
  "${SCRIPT_DIR}/mediamtx.service" > /etc/systemd/system/mediamtx.service
sed "s/User=rodentcam/User=${PI_USER}/g; s/Group=rodentcam/Group=${PI_USER}/g" \
  "${SCRIPT_DIR}/rodentcam-web.service" > /etc/systemd/system/rodentcam-web.service

systemctl daemon-reload
systemctl enable --now mediamtx.service
systemctl enable --now rodentcam-web.service

HOST="$(hostname)"
IP="$(hostname -I | awk '{print $1}')"
echo ""
echo "================================================================"
echo " RodentCam Hardware Diagnosis Console is LIVE!"
echo "   URL : http://${HOST}.local/diagnosis"
echo "   IP  : http://${IP}/diagnosis"
echo "   RTSP: rtsp://${IP}:8554/cam"
echo "================================================================"
