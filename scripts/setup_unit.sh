#!/usr/bin/env bash
# Prepare a freshly flashed Raspberry Pi as a RodentCam / SENTINEL-RAT unit,
# run from your computer over SSH. Safe to run again.
#
# Usage:   ./setup_unit.sh <ssh-target> <device-id> [--tailscale]
# Example: ./setup_unit.sh sentinel@192.168.1.11 sl-01 --tailscale
#
# Steps:
#   1. Set the hostname to <device-id> and keep it across reboots
#      (cloud-init images otherwise reset it from /boot/firmware/user-data).
#   2. Generate the en_US.UTF-8 locale, so SSH from macOS/Linux does not
#      print "invalid locale" / setlocale warnings.
#   3. With --tailscale: install Tailscale and join your tailnet with
#      Tailscale SSH enabled. Prints a login link to approve the Pi.
#      Remote access only works while the Pi has normal internet
#      (Ethernet/Wi-Fi), not over the 2G modem.
#
# If sudo on the Pi needs a password it is asked for here (or set
# ADMIN_SUDO_PASSWORD) and sent over SSH stdin, never on a command line.
set -euo pipefail

TARGET="${1:-}"
DEVICE_ID="${2:-}"
WITH_TS=0
[[ "${3:-}" == "--tailscale" ]] && WITH_TS=1

if [[ -z "$TARGET" || -z "$DEVICE_ID" ]]; then
  echo "Usage: $0 <ssh-target> <device-id> [--tailscale]" >&2
  exit 1
fi
if [[ ! "$DEVICE_ID" =~ ^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$ ]]; then
  echo "Invalid device ID '$DEVICE_ID': use lowercase letters, digits and -" >&2
  exit 1
fi

SUDO_PASS="${ADMIN_SUDO_PASSWORD:-}"
if ! ssh -o BatchMode=yes "$TARGET" 'sudo -n true' 2>/dev/null && [[ -z "$SUDO_PASS" ]]; then
  read -r -s -p "sudo password for $TARGET: " SUDO_PASS; echo
fi

REMOTE_SCRIPT="$(cat <<'REMOTE'
set -euo pipefail
ID="$1"; WITH_TS="$2"

echo "[1/3] Hostname -> $ID"
OLD="$(hostname)"
hostnamectl set-hostname "$ID"
if grep -qE '^127\.0\.1\.1' /etc/hosts; then
  sed -i -E "s/^127\.0\.1\.1.*/127.0.1.1\t$ID/" /etc/hosts
else
  printf '127.0.1.1\t%s\n' "$ID" >> /etc/hosts
fi
if [[ -d /etc/cloud/cloud.cfg.d ]]; then
  printf 'preserve_hostname: true\n' > /etc/cloud/cloud.cfg.d/99-keep-hostname.cfg
fi
if [[ -f /boot/firmware/user-data ]]; then
  sed -i -E "s/^hostname:.*/hostname: $ID/" /boot/firmware/user-data
fi
systemctl restart avahi-daemon 2>/dev/null || true
echo "      $OLD -> $(hostname)"

echo "[2/3] Locale en_US.UTF-8"
if ! locale -a 2>/dev/null | grep -qi '^en_US\.utf8$'; then
  sed -i 's/^# *en_US.UTF-8 UTF-8/en_US.UTF-8 UTF-8/' /etc/locale.gen
  grep -q '^en_US.UTF-8 UTF-8' /etc/locale.gen || echo 'en_US.UTF-8 UTF-8' >> /etc/locale.gen
  locale-gen >/dev/null
  update-locale LANG=en_US.UTF-8
  echo "      generated"
else
  echo "      already present"
fi

if [[ "$WITH_TS" == 1 ]]; then
  echo "[3/3] Tailscale"
  if ! command -v tailscale >/dev/null; then
    curl -fsSL https://tailscale.com/install.sh | sh >/tmp/ts-install.log 2>&1
  fi
  systemctl enable --now tailscaled >/dev/null 2>&1
  if tailscale status >/dev/null 2>&1; then
    tailscale set --ssh --hostname="$ID"
    echo "      already logged in as $ID ($(tailscale ip -4 | head -1))"
  else
    nohup tailscale up --ssh --hostname="$ID" >/tmp/ts-up.log 2>&1 &
    for _ in $(seq 1 15); do
      URL="$(grep -oE 'https://login\.tailscale\.com/[^ ]+' /tmp/ts-up.log | head -1 || true)"
      [[ -n "$URL" ]] && break; sleep 1
    done
    echo "      Approve this Pi in your browser: ${URL:-see /tmp/ts-up.log on the Pi}"
  fi
else
  echo "[3/3] Tailscale skipped (add --tailscale to set it up)"
fi
REMOTE
)"

TMP="/tmp/setup_unit_$$.sh"
printf '%s\n' "$REMOTE_SCRIPT" | ssh "$TARGET" "umask 077; cat > $TMP"
printf '%s\n' "$SUDO_PASS" | ssh "$TARGET" \
  "sudo -S -p '' bash $TMP $(printf '%q ' "$DEVICE_ID" "$WITH_TS"); rc=\$?; rm -f $TMP; exit \$rc"

PI_USER="$(ssh -o BatchMode=yes "$TARGET" whoami 2>/dev/null || echo '<user>')"
echo "Done. Connect with: ssh $PI_USER@$DEVICE_ID.local"
[[ $WITH_TS -eq 1 ]] && echo "In the Tailscale admin console, consider 'Disable key expiry' for $DEVICE_ID."
exit 0
