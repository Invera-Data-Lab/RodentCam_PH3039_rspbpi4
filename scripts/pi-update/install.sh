#!/usr/bin/env bash
# Installs a RodentCam Pi bundle. Run as root by rodentcam-update.
# Keeps the current mode and public-link setting; restarts only the console.
# If the new console does not come up within ~30 s, the previous binary is
# restored.
set -euo pipefail
B="${1:?bundle dir}"
NEW_VERSION="$(cat "$B/VERSION")"

install -d /etc/rodentcam /var/lib/rodentcam
[[ -x /usr/local/bin/rodentcam-web ]] && cp -p /usr/local/bin/rodentcam-web /usr/local/bin/rodentcam-web.prev

install -m 0755 "$B/bin/rodentcam-web" /usr/local/bin/rodentcam-web.new
mv -f /usr/local/bin/rodentcam-web.new /usr/local/bin/rodentcam-web
install -m 0755 "$B/bin/rodentcam-mode" /usr/local/bin/rodentcam-mode
install -m 0755 "$B/bin/rodentcam-update" /usr/local/bin/rodentcam-update
install -m 0644 "$B"/systemd/* /etc/systemd/system/
install -m 0644 "$B/udev/99-audiomoth.rules" /etc/udev/rules.d/99-audiomoth.rules
udevadm control --reload-rules 2>/dev/null || true

# Console needs access to I2C, the modem, the AudioMoth (USB HID) and audio.
if [[ -f /etc/systemd/system/rodentcam-web.service ]]; then
  sed -i 's/^SupplementaryGroups=.*/SupplementaryGroups=i2c dialout plugdev audio/' /etc/systemd/system/rodentcam-web.service
fi

# Hardware watchdog: if the system freezes, the Pi's watchdog chip reboots it
# (~15 s); a shutdown/reboot that hangs is forced after 2 min. Applies from
# the next boot. No "reboot when offline" rule: field units have no internet.
install -d /etc/systemd/system.conf.d
cat > /etc/systemd/system.conf.d/rodentcam-watchdog.conf <<'WD'
[Manager]
RuntimeWatchdogSec=15s
RebootWatchdogSec=2min
WD
# Keep logs across reboots so a crash can be investigated afterwards
# (capped so they cannot fill the SD card).
install -d /var/log/journal /etc/systemd/journald.conf.d
cat > /etc/systemd/journald.conf.d/rodentcam.conf <<'JD'
[Journal]
Storage=persistent
SystemMaxUse=200M
JD
systemctl restart systemd-journald || true

systemctl daemon-reload
systemctl enable --now rodentcam-mode-request.path >/dev/null 2>&1 || true
systemctl enable rodentcam-public.service >/dev/null 2>&1 || true
systemctl enable --now rodentcam-update.timer >/dev/null 2>&1 || true

systemctl restart rodentcam-web
ok=0
for _ in $(seq 1 15); do
  sleep 2
  code="$(curl -s -o /dev/null -w '%{http_code}' --max-time 3 http://127.0.0.1/login || true)"
  if systemctl is-active --quiet rodentcam-web && [[ "$code" =~ ^(200|302)$ ]]; then ok=1; break; fi
done
if [[ $ok -ne 1 ]]; then
  echo "New console did not start; rolling back." >&2
  if [[ -x /usr/local/bin/rodentcam-web.prev ]]; then
    cp -p /usr/local/bin/rodentcam-web.prev /usr/local/bin/rodentcam-web
    systemctl restart rodentcam-web
  fi
  exit 1
fi
# Crash-safe write: temp file, flush to disk, atomic rename, flush the directory.
# (A plain redirect can leave a zero-filled file after a power cut on ext4.)
printf '%s\n' "$NEW_VERSION" > /etc/rodentcam/version.tmp
sync /etc/rodentcam/version.tmp
mv -f /etc/rodentcam/version.tmp /etc/rodentcam/version
sync /etc/rodentcam
echo "Installed $NEW_VERSION."
