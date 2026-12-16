#!/usr/bin/env bash
# Create (or update) a user on a Raspberry Pi over SSH, with the groups a
# RodentCam / SENTINEL-RAT unit needs, and install this computer's SSH key
# for that user.
#
# Usage:   ./create_pi_user.sh <admin-ssh-target> <new-user> [--no-sudo]
# Example: ./create_pi_user.sh rodentcam@192.168.1.11 sentinel
#          ./create_pi_user.sh sl-01 viewer --no-sudo
#
# <admin-ssh-target> is an existing account on the Pi that can use sudo.
#
# Passwords are asked for here and never put on a command line:
#   - the new user's password is hashed on this computer and only the hash
#     is sent to the Pi;
#   - the admin's sudo password (if sudo asks for one) goes over SSH stdin.
# For non-interactive use set PI_USER_PASSWORD and/or ADMIN_SUDO_PASSWORD.
set -euo pipefail

ADMIN="${1:-}"
NEW_USER="${2:-}"
WITH_SUDO=1
[[ "${3:-}" == "--no-sudo" ]] && WITH_SUDO=0

if [[ -z "$ADMIN" || -z "$NEW_USER" ]]; then
  echo "Usage: $0 <admin-ssh-target> <new-user> [--no-sudo]" >&2
  exit 1
fi
if [[ ! "$NEW_USER" =~ ^[a-z_][a-z0-9_-]{0,31}$ ]]; then
  echo "Invalid username: use lowercase letters, digits, - or _" >&2
  exit 1
fi

KEY_PUB="$HOME/.ssh/id_ed25519.pub"
[[ -f "$KEY_PUB" ]] || { echo "No $KEY_PUB; run setup_ssh_key.sh first" >&2; exit 1; }
PUBKEY="$(cat "$KEY_PUB")"

# New user's password -> SHA-512 crypt hash (computed locally).
PASS="${PI_USER_PASSWORD:-}"
if [[ -z "$PASS" ]]; then
  read -r -s -p "Password for new user $NEW_USER: " PASS; echo
  read -r -s -p "Repeat password: " PASS2; echo
  [[ "$PASS" == "$PASS2" ]] || { echo "Passwords do not match" >&2; exit 1; }
fi
[[ -n "$PASS" ]] || { echo "Empty password not allowed" >&2; exit 1; }
HASH="$(printf '%s' "$PASS" | openssl passwd -6 -stdin)"
unset PASS PASS2

# Does the admin need a password for sudo?
SUDO_PASS="${ADMIN_SUDO_PASSWORD:-}"
if ! ssh -o BatchMode=yes "$ADMIN" 'sudo -n true' 2>/dev/null; then
  if [[ -z "$SUDO_PASS" ]]; then
    read -r -s -p "sudo password for $ADMIN: " SUDO_PASS; echo
  fi
fi

# Groups: camera (video), modem /dev/ttyUSB0 (dialout), GPIO/I2C/SPI for the
# thermal camera and SHT45, network and USB devices.
GROUPS_WANTED="video,dialout,gpio,i2c,spi,plugdev,netdev,render,input,audio,users"
[[ $WITH_SUDO -eq 1 ]] && GROUPS_WANTED="sudo,adm,$GROUPS_WANTED"

REMOTE_SCRIPT="$(cat <<'REMOTE'
set -euo pipefail
U="$1"; WANT="$2"; HASH="$3"; PUBKEY="$4"
if id "$U" >/dev/null 2>&1; then
  echo "   user $U exists, updating"
else
  useradd -m -s /bin/bash "$U"
  echo "   created user $U"
fi
G=""
IFS=',' read -ra ARR <<<"$WANT"
for g in "${ARR[@]}"; do getent group "$g" >/dev/null && G="${G:+$G,}$g"; done
usermod -aG "$G" -p "$HASH" "$U"
H="$(getent passwd "$U" | cut -d: -f6)"
install -d -m 700 -o "$U" -g "$U" "$H/.ssh"
touch "$H/.ssh/authorized_keys"
grep -qxF "$PUBKEY" "$H/.ssh/authorized_keys" || echo "$PUBKEY" >> "$H/.ssh/authorized_keys"
chown "$U:$U" "$H/.ssh/authorized_keys"; chmod 600 "$H/.ssh/authorized_keys"
echo "   groups: $(id -nG "$U")"
REMOTE
)"

echo "==> Creating/updating '$NEW_USER' on $ADMIN"
TMP="/tmp/create_user_$$.sh"
printf '%s\n' "$REMOTE_SCRIPT" | ssh "$ADMIN" "umask 077; cat > $TMP"
# stdin carries only the sudo password (ignored if sudo does not ask).
printf '%s\n' "$SUDO_PASS" | ssh "$ADMIN" \
  "sudo -S -p '' bash $TMP $(printf '%q ' "$NEW_USER" "$GROUPS_WANTED" "$HASH" "$PUBKEY"); rc=\$?; rm -f $TMP; exit \$rc"

HOST="$(ssh "$ADMIN" 'hostname -I | awk "{print \$1}"')"
echo "==> Testing key login as $NEW_USER@$HOST"
ssh -o BatchMode=yes -o ConnectTimeout=8 -o StrictHostKeyChecking=accept-new \
  "$NEW_USER@$HOST" 'echo "OK: $(whoami) on $(hostname)"'
