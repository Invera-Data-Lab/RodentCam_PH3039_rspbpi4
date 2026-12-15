# RodentCam_PH3039_rspbpi4

Headless Raspberry Pi 4 provisioning, OS flashing, and setup tooling for the **RodentCam (PH 3039)** project by **Invera Data Lab**.

## Repository Structure

```text
.
├── images/          # Place Raspberry Pi OS images (.img, .img.xz, .img.gz) here (gitignored, kept via .gitkeep)
├── flash_tui/       # Cross-platform Rust + Ratatui terminal UI flasher (Linux, macOS, Windows)
├── camera_web/      # Lightweight Go + MediaMTX Hardware Diagnosis Console (http://<host>.local/diagnosis)
├── LICENSE          # MIT License
└── README.md
```

---

## `flash_tui` — Cross-Platform Raspberry Pi OS Flasher (Linux, macOS, Windows)

`flash_tui` is a single-binary Rust + [Ratatui](https://ratatui.rs/) terminal application designed to flash and headlessly configure **Raspberry Pi OS Lite (Trixie / Bookworm)** without needing a micro-HDMI cable or external monitor.

### Features
- **Automatic `images/` discovery & selection**: Automatically locates `images/` and lets you pick when multiple files exist.
- **Raspberry Pi OS compatibility verification**: Before proceeding, inspects each image's compression format and MBR partition table (FAT32 `bootfs` + Linux `rootfs`) and blocks incompatible files (such as `.tar.gz` rootfs archives or corrupted images).
- **Safe removable drive detection**: Detects USB / microSD card readers on **Linux**, **macOS**, and **Windows** while excluding internal system drives.
- **Headless user & SSH setup**: Configure username, password (hashed in pure Rust with SHA-512 `$6$`), hostname (`.local` via Avahi mDNS), Wi-Fi country code, timezone, and optional local SSH public key (`~/.ssh/id_ed25519.pub`).
- **Multi-Wi-Fi + Ethernet fallback**: Add as many Wi-Fi SSIDs and passwords as needed (or press `i` to import saved Wi-Fi networks on Linux/Windows), with `eth0` DHCP always enabled for direct RJ45 fallback.
- **Direct 1 MiB streaming I/O & pure-Rust FAT32 injection**: Streams `.img`, `.img.xz`, or `.img.gz` in 1 MiB aligned unbuffered blocks (preventing cheap USB SD card reader disconnects) and writes `ssh`, `cmdline.txt`, `network-config`, and `user-data` directly into the FAT32 `bootfs` partition via `fatfs` — no external `dd`, `xz`, `openssl`, or OS mount race conditions required.

### Prerequisites
- [Rust toolchain](https://rustup.rs/) (`cargo` and `rustc`)
- Place a Raspberry Pi OS Lite image (e.g., `2026-12-11-raspios-trixie-arm64-lite.img.xz`) inside `images/`

### Build & Run

#### 1. Build
```bash
cd flash_tui
cargo build --release
```

#### 2. Check images (optional non-interactive test)
```bash
./target/release/flash_tui --check-images
```

#### 3. Launch the interactive TUI (elevated privileges required to write raw SD cards)

- **Linux:**
  ```bash
  sudo ./flash_tui/target/release/flash_tui
  ```
- **macOS:**
  ```bash
  sudo ./flash_tui/target/release/flash_tui
  ```
- **Windows (PowerShell as Administrator):**
  ```powershell
  .\flash_tui\target\release\flash_tui.exe
  ```

You can also pass a custom images directory at any time:
```bash
flash_tui --images-dir /path/to/images
```

### TUI Workflow & Keybindings
1. **Step 1 — Image**: `↑`/`↓` select image, `r` rescan `images/`, `Enter` verify compatibility & continue.
2. **Step 2 — Drive**: `↑`/`↓` select target removable microSD/USB drive, `r` refresh, `Enter` continue.
3. **Step 3 — Account & Host**: `Tab`/`↑`/`↓` move between fields (username, password, confirm, hostname, Wi-Fi country, timezone, SSH key), `Space` toggle SSH key, `F2` show/hide password, `Enter` continue.
4. **Step 4 — Wi-Fi & Network**: `a` add Wi-Fi, `e` edit, `d` delete, `i` import saved Wi-Fi (Linux/Windows), `F2` show/hide passwords, `Enter` continue.
5. **Step 5 — Review & Confirm**: Verify all settings, type `YES`, and press `Enter` to start flashing.
6. **Step 6 — Flash**: Live progress bar, throughput (MiB/s), and configuration log. Wait until `DONE!` before unplugging the card.

---

## Connecting to the Raspberry Pi 4 (Headless SSH)

1. Insert the flashed microSD card into the Raspberry Pi 4 and power it on.
2. Wait **60–90 seconds** on first boot (partition resize + `cloud-init` + Wi-Fi association).
3. SSH in from your computer:
   ```bash
   ssh <username>@<hostname>.local
   ```

### RJ45 Direct Ethernet Fallback (if Wi-Fi is unavailable or uses AP isolation)
The Pi's `eth0` is preconfigured for DHCP. Connect an RJ45 cable directly between your computer and the Pi 4, then share your computer's internet over Ethernet:

- **Linux (NetworkManager):**
  ```bash
  # Create once (manual profile so it never interferes with campus/office LANs):
  nmcli connection add type ethernet ifname enp3s0 con-name "Pi-Ethernet-Share" ipv4.method shared ipv6.method ignore connection.autoconnect no

  # Activate when plugged directly into the Pi:
  nmcli connection up Pi-Ethernet-Share

  # Find Pi IP or connect via mDNS:
  ssh <username>@<hostname>.local
  ip neigh show dev enp3s0

  # Stop sharing when finished:
  nmcli connection down Pi-Ethernet-Share
  ```
- **macOS:** System Settings → General → Sharing → **Internet Sharing** (Share from Wi-Fi to Ethernet/USB-Ethernet).
- **Windows:** Control Panel → Network Connections → Wi-Fi Properties → Sharing → **Allow other network users to connect** (select Ethernet).

---

## `camera_web` — Lightweight Hardware Diagnosis Console (`Go` + `MediaMTX`)

`camera_web` provides a minimal white 3-tab browser dashboard at **`http://<hostname>.local/diagnosis`** (e.g., `http://raspbpi4.local/diagnosis` or `http://10.42.0.70/diagnosis`) using **MediaMTX** (~28 MB) + a single static **Go** binary (~6.3 MB with embedded HTML/CSS/JS) — total footprint **under ~35 MB** on the Pi 4.

### Capabilities
- **Tab 1 — Camera Module 3 (IMX708)**: Hardware H.264 WebRTC streaming (~200 ms latency), Camera ON/OFF, live autofocus/manual lens focus, HDR, exposure/shutter/gain/AWB, resolution/FPS/bitrate, H.264 `.mp4` recording, and instant JPEG snapshots.
- **Tab 2 — Temp Sensor (Adafruit SHT45)**: Pure-Go `/dev/i2c-1` (`0x44`) driver with Sensirion CRC-8 validation, live Temperature (°C), Relative Humidity (%), Dew Point (°C), min/max stats, and a 2-second updating SVG trend chart (`/api/sensor`).
- **Tab 3 — GSM & GPS (Waveshare SIM868)**: Pure-Go `/dev/ttyUSB0` AT driver displaying live 2G signal strength (CSQ / dBm), carrier, network registration, IMEI, module SIM (`+94768728494`), live GNSS coordinates embedded on **OpenStreetMap**, and a 20-word-capped **SMS diagnostic tester** (`/api/gsm`, `/api/gsm/sms`).

### One-Command Deploy from Your Laptop to the Raspberry Pi 4
```bash
cd camera_web/deploy
./deploy_to_pi.sh rodentcam@10.42.0.70
```
This cross-compiles `rodentcam-web` for `linux/arm64`, installs ARM64 MediaMTX if missing, enables I2C & `dialout` permissions, starts `mediamtx.service` and `rodentcam-web.service` on port 80, and prints the live URL:
- `http://raspbpi4.local/diagnosis` (or `http://10.42.0.70/diagnosis`)
- RTSP feed (for VLC / OpenCV / AI pipelines): `rtsp://10.42.0.70:8554/cam`

---

## Running Tests

```bash
# Rust flash_tui tests
cd flash_tui && cargo test

# Go camera_web tests
cd ../camera_web && go test ./...
```

## License

This project is licensed under the [MIT License](LICENSE).
