#!/usr/bin/env bash
set -euo pipefail

# Cross-compiles rodentcam-web for Raspberry Pi 4 (ARM64) and deploys it over SSH.
# Usage: ./deploy_to_pi.sh <user>@<host_or_ip> [SIM_NUMBER]
# Example: ./deploy_to_pi.sh rodentcam@10.42.0.70 +94768728494

TARGET="${1:-}"
SIM_NUMBER="${2:-+94768728494}"
if [[ -z "${TARGET}" ]]; then
  echo "Usage: $0 <user>@<pi-host-or-ip> [SIM_NUMBER]"
  echo "Example: $0 rodentcam@10.42.0.70 +94768728494"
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
ssh -t "${TARGET}" "sed -i 's/-sim-number [^ ]*/-sim-number ${SIM_NUMBER}/' /tmp/rodentcam-deploy/rodentcam-web.service && chmod +x /tmp/rodentcam-deploy/install_on_pi.sh && sudo /tmp/rodentcam-deploy/install_on_pi.sh '${PI_USER}'"
