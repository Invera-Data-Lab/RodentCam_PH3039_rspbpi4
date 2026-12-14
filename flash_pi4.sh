#!/usr/bin/env bash
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
IMG_XZ="${SCRIPT_DIR}/images/2026-12-11-raspios-trixie-arm64-lite.img.xz"
TARGET_VID="05e3"
TARGET_PID="0751"
WIFI_COUNTRY="LK"
TIMEZONE="Asia/Colombo"

if [[ "${EUID}" -ne 0 ]]; then
  echo "ERROR: Please run this script with sudo:"
  echo "  sudo $0"
  exit 1
fi

if [[ ! -f "${IMG_XZ}" ]]; then
  echo "ERROR: Image file not found: ${IMG_XZ}"
  exit 1
fi

for cmd in xz dd lsblk partprobe udevadm openssl python3 nmcli mount umount sync; do
  if ! command -v "${cmd}" >/dev/null 2>&1; then
    echo "ERROR: Required command '${cmd}' not found."
    exit 1
  fi
done

# Locate the Genesys Logic microSD card reader (05e3:0751)
MATCHES=()
for blk in /sys/block/sd*; do
  [[ -e "${blk}" ]] || continue
  real_path="$(readlink -f "${blk}")"
  cur="${real_path}"
  found_usb=""
  while [[ "${cur}" != "/" && "${cur}" != "/sys" ]]; do
    if [[ -f "${cur}/idVendor" && -f "${cur}/idProduct" ]]; then
      vid="$(cat "${cur}/idVendor" 2>/dev/null || true)"
      pid="$(cat "${cur}/idProduct" 2>/dev/null || true)"
      if [[ "${vid}" == "${TARGET_VID}" && "${pid}" == "${TARGET_PID}" ]]; then
        found_usb="${cur}"
        break
      fi
    fi
    cur="$(dirname "${cur}")"
  done
  if [[ -n "${found_usb}" ]]; then
    dev_name="$(basename "${blk}")"
    busnum="$(cat "${found_usb}/busnum" 2>/dev/null || echo "?")"
    devnum="$(cat "${found_usb}/devnum" 2>/dev/null || echo "?")"
    MATCHES+=("/dev/${dev_name}|${busnum}|${devnum}")
  fi
done

if [[ "${#MATCHES[@]}" -eq 0 ]]; then
  echo "ERROR: No microSD reader with USB ID ${TARGET_VID}:${TARGET_PID} found."
  echo "Make sure the microSD card reader is plugged in and try again."
  exit 1
elif [[ "${#MATCHES[@]}" -gt 1 ]]; then
  echo "ERROR: Multiple ${TARGET_VID}:${TARGET_PID} devices found; unplug extras first:"
  printf '  %s\n' "${MATCHES[@]}"
  exit 1
fi

IFS='|' read -r DEV BUSNUM DEVNUM <<< "${MATCHES[0]}"
DEV_SIZE="$(lsblk -dn -o SIZE "${DEV}")"
DEV_MODEL="$(lsblk -dn -o MODEL "${DEV}")"

echo "================================================================"
echo " Target microSD Device Detected"
echo "   Device : ${DEV} (${DEV_SIZE}, ${DEV_MODEL})"
echo "   USB    : Bus ${BUSNUM} Device ${DEVNUM} (ID ${TARGET_VID}:${TARGET_PID})"
echo "   Image  : $(basename "${IMG_XZ}")"
echo "================================================================"
echo ""

# Prompt for Pi login credentials
DEFAULT_USER="${SUDO_USER:-pi}"
read -rp "Raspberry Pi SSH username [${DEFAULT_USER}]: " PI_USER
PI_USER="${PI_USER:-${DEFAULT_USER}}"

if ! [[ "${PI_USER}" =~ ^[a-z][a-z0-9-]{0,31}$ ]] || [[ "${PI_USER}" == "root" ]]; then
  echo "ERROR: Invalid username '${PI_USER}'. Use lowercase letters, digits, hyphens (not root)."
  exit 1
fi

while true; do
  read -rsp "Raspberry Pi password for '${PI_USER}': " PI_PASS
  echo ""
  if [[ -z "${PI_PASS}" ]]; then
    echo "Password cannot be empty."
    continue
  fi
  read -rsp "Confirm password: " PI_PASS2
  echo ""
  if [[ "${PI_PASS}" != "${PI_PASS2}" ]]; then
    echo "Passwords do not match. Try again."
    continue
  fi
  break
done

read -rp "Raspberry Pi hostname [raspberrypi]: " PI_HOST
PI_HOST="${PI_HOST:-raspberrypi}"

echo ""
echo "WARNING: ALL DATA ON ${DEV} (${DEV_SIZE}) WILL BE ERASED!"
read -rp "Type YES to flash and configure ${DEV}: " CONFIRM
if [[ "${CONFIRM}" != "YES" ]]; then
  echo "Aborted."
  exit 0
fi

# Generate SHA-512 password hash
PI_PASS_HASH="$(printf '%s' "${PI_PASS}" | openssl passwd -6 -stdin)"
unset PI_PASS PI_PASS2

# Ensure an SSH public key exists for the desktop user so key-based SSH works too
SSH_PUBKEY=""
if [[ -n "${SUDO_USER:-}" && "${SUDO_USER}" != "root" ]]; then
  REAL_HOME="$(getent passwd "${SUDO_USER}" | cut -d: -f6)"
  if [[ -f "${REAL_HOME}/.ssh/id_ed25519.pub" ]]; then
    SSH_PUBKEY="$(cat "${REAL_HOME}/.ssh/id_ed25519.pub")"
  elif [[ -f "${REAL_HOME}/.ssh/id_rsa.pub" ]]; then
    SSH_PUBKEY="$(cat "${REAL_HOME}/.ssh/id_rsa.pub")"
  else
    echo "Generating SSH keypair at ${REAL_HOME}/.ssh/id_ed25519 for passwordless SSH..."
    sudo -u "${SUDO_USER}" mkdir -p "${REAL_HOME}/.ssh"
    chmod 700 "${REAL_HOME}/.ssh"
    sudo -u "${SUDO_USER}" ssh-keygen -t ed25519 -N "" -f "${REAL_HOME}/.ssh/id_ed25519" -C "${SUDO_USER}@$(hostname)"
    SSH_PUBKEY="$(cat "${REAL_HOME}/.ssh/id_ed25519.pub")"
  fi
fi

# Unmount any mounted partitions on target device
echo ""
echo "[1/5] Unmounting existing partitions on ${DEV}..."
for p in "${DEV}"*; do
  [[ "${p}" == "${DEV}" ]] && continue
  if findmnt -n "${p}" >/dev/null 2>&1; then
    umount "${p}" || umount -l "${p}"
  fi
done

# Flash image using direct 1 MiB I/O to avoid overwhelming USB SD card readers
echo "[2/5] Flashing $(basename "${IMG_XZ}") to ${DEV} (direct I/O, ~2-4 minutes)..."
xz -dc "${IMG_XZ}" | dd of="${DEV}" bs=1M iflag=fullblock oflag=direct status=progress
sync

echo "[3/5] Reloading partition table..."
partprobe "${DEV}" || true
udevadm settle --timeout=15 || true
sleep 2

PART1="${DEV}1"
PART2="${DEV}2"
if [[ ! -b "${PART1}" || ! -b "${PART2}" ]]; then
  echo "ERROR: Expected partitions ${PART1} and ${PART2} did not appear after flashing."
  exit 1
fi

echo "      Checking ext4 filesystem integrity on ${PART2}..."
if command -v e2fsck >/dev/null 2>&1; then
  e2fsck -fn "${PART2}"
fi

MNT_BASE="$(mktemp -d /tmp/rpi4-flash.XXXXXX)"
MNT_BOOT="${MNT_BASE}/bootfs"
MNT_ROOT="${MNT_BASE}/rootfs"
mkdir -p "${MNT_BOOT}" "${MNT_ROOT}"

cleanup() {
  set +e
  sync
  if mountpoint -q "${MNT_BOOT}" 2>/dev/null; then umount "${MNT_BOOT}"; fi
  if mountpoint -q "${MNT_ROOT}" 2>/dev/null; then umount "${MNT_ROOT}"; fi
  rmdir "${MNT_BOOT}" "${MNT_ROOT}" "${MNT_BASE}" 2>/dev/null || true
}
trap cleanup EXIT

mount "${PART1}" "${MNT_BOOT}"
mount -o ro "${PART2}" "${MNT_ROOT}"

# Verify rootfs is intact (prevents null-byte corruption like the previous flash)
echo "[4/5] Verifying rootfs integrity and writing headless cloud-init config..."
if ! grep -q "PARTUUID=" "${MNT_ROOT}/etc/fstab" 2>/dev/null; then
  echo "ERROR: /etc/fstab on ${PART2} looks corrupted or empty! Flash verification failed."
  exit 1
fi
echo "      Verified rootfs /etc/fstab is intact."

# Enable SSH flag file (handled by sshswitch.service in addition to cloud-init)
touch "${MNT_BOOT}/ssh"

# Set kernel Wi-Fi regulatory domain on cmdline.txt (single line)
CMDLINE_FILE="${MNT_BOOT}/cmdline.txt"
if ! grep -q "cfg80211.ieee80211_regdom=" "${CMDLINE_FILE}"; then
  CURRENT_CMDLINE="$(tr -d '\r\n' < "${CMDLINE_FILE}")"
  printf '%s cfg80211.ieee80211_regdom=%s\n' "${CURRENT_CMDLINE}" "${WIFI_COUNTRY}" > "${CMDLINE_FILE}"
fi

# Generate bootfs/network-config and bootfs/user-data safely with Python + PyYAML
PI_USER="${PI_USER}" \
PI_PASS_HASH="${PI_PASS_HASH}" \
PI_HOST="${PI_HOST}" \
SSH_PUBKEY="${SSH_PUBKEY}" \
WIFI_COUNTRY="${WIFI_COUNTRY}" \
TIMEZONE="${TIMEZONE}" \
MNT_BOOT="${MNT_BOOT}" \
python3 - <<'PYEOF'
import os
import subprocess
import sys
import uuid
import yaml

boot_dir = os.environ["MNT_BOOT"]
wifi_country = os.environ["WIFI_COUNTRY"]
pi_user = os.environ["PI_USER"]
pi_pass_hash = os.environ["PI_PASS_HASH"]
pi_host = os.environ["PI_HOST"]
ssh_pubkey = os.environ.get("SSH_PUBKEY", "").strip()
timezone = os.environ["TIMEZONE"]

# Target saved NetworkManager profiles (in priority order)
candidate_profiles = [
    "Think Tank Technologies",
    "TSS_s20_plus",
    "UOC_Staff",
    "UOC Staff",
]

wifi_entries = []
for profile in candidate_profiles:
    try:
        ssid = subprocess.check_output(
            ["nmcli", "-g", "802-11-wireless.ssid", "connection", "show", profile],
            text=True,
            stderr=subprocess.DEVNULL,
        ).strip()
        psk = subprocess.check_output(
            ["nmcli", "-s", "-g", "802-11-wireless-security.psk", "connection", "show", profile],
            text=True,
            stderr=subprocess.DEVNULL,
        ).strip()
        if ssid:
            wifi_entries.append((ssid, psk))
            print(f"      Added Wi-Fi network: {ssid}")
    except subprocess.CalledProcessError:
        print(f"      Skipped (not found in NetworkManager): {profile}")

if not wifi_entries:
    print("ERROR: Could not read any of the requested Wi-Fi profiles from NetworkManager.", file=sys.stderr)
    sys.exit(1)

# Netplan's NetworkManager backend on Trixie drops extra APs when multiple SSIDs share wlan0,
# so configure eth0 + primary Wi-Fi here and write all SSIDs as individual .nmconnection files.
primary_ssid, primary_psk = wifi_entries[0]
primary_ap = {"password": primary_psk} if primary_psk else {}

network_config = {
    "network": {
        "version": 2,
        "renderer": "NetworkManager",
        "ethernets": {
            "eth0": {
                "dhcp4": True,
                "optional": True,
            }
        },
        "wifis": {
            "wlan0": {
                "dhcp4": True,
                "optional": True,
                "regulatory-domain": wifi_country,
                "access-points": {primary_ssid: primary_ap},
            }
        },
    }
}

write_files = []
for idx, (ssid, psk) in enumerate(wifi_entries, start=1):
    nm_lines = [
        "[connection]",
        f"id=wifi-{idx:02d}-{ssid}",
        f"uuid={uuid.uuid4()}",
        "type=wifi",
        "autoconnect=true",
        "",
        "[wifi]",
        "mode=infrastructure",
        f"ssid={ssid}",
    ]
    if psk:
        nm_lines += ["", "[wifi-security]", "key-mgmt=wpa-psk", f"psk={psk}"]
    nm_lines += [
        "",
        "[ipv4]",
        "method=auto",
        "",
        "[ipv6]",
        "addr-gen-mode=default",
        "method=auto",
        "",
        "[proxy]",
        "",
    ]
    write_files.append({
        "path": f"/etc/NetworkManager/system-connections/pi-wifi-{idx:02d}.nmconnection",
        "owner": "root:root",
        "permissions": "0600",
        "content": "\n".join(nm_lines),
    })

user_entry = {
    "name": pi_user,
    "gecos": pi_user,
    "groups": [
        "adm", "dialout", "cdrom", "audio", "users", "sudo",
        "video", "games", "plugdev", "input", "gpio", "spi",
        "i2c", "netdev", "render", "lpadmin",
    ],
    "sudo": "ALL=(ALL) NOPASSWD:ALL",
    "shell": "/bin/bash",
    "lock_passwd": False,
    "passwd": pi_pass_hash,
}
if ssh_pubkey:
    user_entry["ssh_authorized_keys"] = [ssh_pubkey]

user_data = {
    "hostname": pi_host,
    "manage_etc_hosts": True,
    "timezone": timezone,
    "enable_ssh": True,
    "ssh_pwauth": True,
    "users": [user_entry],
    "write_files": write_files,
    "bootcmd": [
        "rfkill unblock wifi",
    ],
    "runcmd": [
        f"raspi-config nonint do_wifi_country {wifi_country}",
        "rfkill unblock wifi",
        "nmcli radio wifi on",
        "nmcli connection reload",
        "nmcli device wifi rescan || true",
        "systemctl enable --now avahi-daemon",
        "systemctl enable --now ssh",
    ],
}

net_path = os.path.join(boot_dir, "network-config")
ud_path = os.path.join(boot_dir, "user-data")

with open(net_path, "w", encoding="utf-8") as f:
    yaml.safe_dump(network_config, f, sort_keys=False, default_flow_style=False)

with open(ud_path, "w", encoding="utf-8") as f:
    f.write("#cloud-config\n")
    yaml.safe_dump(user_data, f, sort_keys=False, default_flow_style=False)

# Validate both YAML files by re-parsing them
with open(net_path, "r", encoding="utf-8") as f:
    parsed_net = yaml.safe_load(f)
    assert "network" in parsed_net and parsed_net["network"]["version"] == 2

with open(ud_path, "r", encoding="utf-8") as f:
    parsed_ud = yaml.safe_load(f)
    assert parsed_ud["hostname"] == pi_host and parsed_ud["enable_ssh"] is True

print("      Validated bootfs/network-config and bootfs/user-data YAML.")
PYEOF

echo "[5/5] Flushing buffers and safely unmounting ${DEV}..."
sync
umount "${MNT_BOOT}"
umount "${MNT_ROOT}"
sync
blockdev --flushbufs "${DEV}" 2>/dev/null || true

# Ensure RJ45 fallback sharing profile exists on this laptop (manual activation, safe on campus LANs)
if nmcli device status | awk '$1=="enp3s0"' | grep -q enp3s0; then
  if ! nmcli -t -f NAME connection show | grep -Fxq "Pi-Ethernet-Share"; then
    nmcli connection add \
      type ethernet \
      ifname enp3s0 \
      con-name "Pi-Ethernet-Share" \
      ipv4.method shared \
      ipv6.method ignore \
      connection.autoconnect no >/dev/null
    echo "      Created laptop RJ45 sharing profile: 'Pi-Ethernet-Share' (manual activation)."
  else
    echo "      Laptop RJ45 sharing profile 'Pi-Ethernet-Share' already exists."
  fi
fi

echo ""
echo "================================================================"
echo " DONE! You can safely unplug the microSD card now."
echo "================================================================"
echo ""
echo "Next steps:"
echo "  1. Insert the microSD card into your Raspberry Pi 4 and power it on."
echo "  2. Wait ~60-90 seconds for first-boot resize + cloud-init + Wi-Fi."
echo "  3. SSH over Wi-Fi:"
echo "       ssh ${PI_USER}@${PI_HOST}.local"
echo ""
echo "If Wi-Fi fails or AP isolation blocks SSH (RJ45 fallback):"
echo "  1. Connect an RJ45 cable between your laptop and the Raspberry Pi 4."
echo "  2. Run on your laptop:"
echo "       nmcli connection up Pi-Ethernet-Share"
echo "  3. Wait ~15 seconds, then SSH:"
echo "       ssh ${PI_USER}@${PI_HOST}.local"
echo "     (or check the Pi's IP with: ip neigh show dev enp3s0)"
echo "  4. When finished with direct cable sharing, disconnect it with:"
echo "       nmcli connection down Pi-Ethernet-Share"
