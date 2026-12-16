#!/usr/bin/env bash
# Set up passwordless SSH from this computer to a Raspberry Pi.
#
# Usage:  ./setup_ssh_key.sh <user>@<pi-ip-or-host> [alias]
# Example: ./setup_ssh_key.sh sentinel@192.168.1.11 sl-01
#
# - Creates ~/.ssh/id_ed25519 if it does not exist
# - Copies the public key to the Pi (asks for the Pi password once)
# - Adds a shortcut to ~/.ssh/config so you can type:  ssh <alias>
set -euo pipefail

TARGET="${1:-}"
ALIAS="${2:-}"
if [[ -z "$TARGET" || "$TARGET" != *@* ]]; then
  echo "Usage: $0 <user>@<pi-ip-or-host> [alias]" >&2
  exit 1
fi
PI_USER="${TARGET%@*}"
PI_HOST="${TARGET#*@}"
KEY="$HOME/.ssh/id_ed25519"

mkdir -p "$HOME/.ssh" && chmod 700 "$HOME/.ssh"

if [[ ! -f "$KEY" ]]; then
  echo "==> Creating SSH key $KEY"
  ssh-keygen -t ed25519 -f "$KEY" -N "" -C "$(whoami)@$(hostname -s)"
else
  echo "==> Using existing key $KEY"
fi

echo "==> Copying key to $TARGET (enter the Pi password if asked)"
ssh-copy-id -i "$KEY.pub" -o StrictHostKeyChecking=accept-new "$TARGET"

if [[ -n "$ALIAS" ]]; then
  CFG="$HOME/.ssh/config"
  touch "$CFG" && chmod 600 "$CFG"
  if grep -qE "^Host .*\b$ALIAS\b" "$CFG"; then
    echo "==> Shortcut '$ALIAS' already in $CFG (left unchanged)"
  else
    printf '\nHost %s\n    HostName %s\n    User %s\n    IdentityFile %s\n    IdentitiesOnly yes\n' \
      "$ALIAS" "$PI_HOST" "$PI_USER" "$KEY" >> "$CFG"
    echo "==> Added shortcut: ssh $ALIAS"
  fi
fi

echo "==> Testing key login"
ssh -o BatchMode=yes -o ConnectTimeout=8 -i "$KEY" "$TARGET" 'echo "OK: logged in as $(whoami) on $(hostname)"'
