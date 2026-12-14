#!/usr/bin/env bash
set -euo pipefail

# Cross-compiles rodentcam-web for Raspberry Pi 4 (ARM64) and deploys it over SSH.
# Usage: ./deploy_to_pi.sh <user>@<host_or_ip>
# Example: ./deploy_to_pi.sh rodentcam@192.168.1.21

TARGET="${1:-}"
if [[ -z "${TARGET}" ]]; then
  echo "Usage: $0 <user>@<pi-host-or-ip>"
  echo "Example: $0 rodentcam@192.168.1.21"
  exit 1
fi

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
APP_DIR="$(cd "${SCRIPT_DIR}/.." && pwd)"
PI_USER="${TARGET%@*}"
OUT_BIN="${APP_DIR}/bin/rodentcam-web"

mkdir -p "${APP_DIR}/bin"

echo "[1/3] Cross-compiling rodentcam-web for Raspberry Pi 4 (linux/arm64)..."
(
  cd "${APP_DIR}"
  CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build -trimpath -ldflags="-s -w" -o "${OUT_BIN}" .
)
echo "      Built ${OUT_BIN} ($(du -h "${OUT_BIN}" | awk '{print $1}'))"

echo "[2/3] Copying binary & deploy configs to ${TARGET}:/tmp/rodentcam-deploy..."
ssh "${TARGET}" "mkdir -p /tmp/rodentcam-deploy"
scp \
  "${OUT_BIN}" \
  "${SCRIPT_DIR}/mediamtx.yml" \
  "${SCRIPT_DIR}/mediamtx.service" \
  "${SCRIPT_DIR}/rodentcam-web.service" \
  "${SCRIPT_DIR}/install_on_pi.sh" \
  "${TARGET}:/tmp/rodentcam-deploy/"

echo "[3/3] Running installer on Raspberry Pi 4..."
ssh -t "${TARGET}" "chmod +x /tmp/rodentcam-deploy/install_on_pi.sh && sudo /tmp/rodentcam-deploy/install_on_pi.sh '${PI_USER}'"
