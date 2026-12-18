# RodentCam_PH3039_rspbpi4

Headless Raspberry Pi 4 setup, microSD flashing tool, and lightweight browser hardware diagnosis console for the **RodentCam (PH 3039 / SENTINEL-RAT)** project by **Invera Data Lab**.

Everything works **headlessly** (no micro-HDMI cable or external monitor required) from **Windows, macOS, or Linux**.

## What runs on the Pi

One Raspberry Pi 4 unit runs **two systems** that share the same camera and SIM868 modem:

| System | What it is | Where |
|---|---|---|
| **Diagnosis console** (this repo, `camera_web/`) | Browser console: live camera, GPS/SMS test, SHT45, AudioMoth, Pi health, logs, settings | `/diagnosis` (short route `/console`) |
| **Rodent-client** (separate repo, maintained by Hammad; our fork adds opt-in sharing) | The monitoring system: records on motion, uploads over 2G to the project server | dashboard on `:8080` (route `/monitor`) |

Only one process can hold the camera or the modem, so they either **share** them ("Both systems running": the console shows the recorder's frame about once a second and takes the uploader's lock for modem commands) or **take turns** ("Smooth video only": full-speed live video, recording paused). See [Running Both Systems at Once](#running-both-systems-at-once-console--rodent-client).

---

## Repository Structure

```text
.
├── images/              # Raspberry Pi OS Lite image (.img / .img.xz) for flash_tui (gitignored)
├── flash_tui/           # Rust TUI that flashes the microSD and pre-configures Wi-Fi + SSH
├── camera_web/          # Go console: home page (/), console (/diagnosis, /console), API, login, System tab
│   ├── internal/        # camera (MediaMTX), gsm (SIM868 + modem lock), sensor (SHT45),
│   │                    # audiomoth, pipeline (read-only view of Rodent-client), sysinfo (Pi health)
│   ├── web/             # embedded UI: index.html, home.html, login.html, system.js, vendor/leaflet
│   └── deploy/          # Windows/Linux/macOS deploy scripts, caddy/ (HTTPS proxy),
│                        # mode/ (mode-switch + public-link units)
├── scripts/             # setup_ssh_key.sh, create_pi_user.sh, setup_unit.sh,
│                        # rodentcam-mode (modes + public link), package-pi.sh, pi-update/ (self-update)
├── .github/workflows/   # pi-release.yml: tests + builds the Pi bundle, publishes pi-latest
├── LICENSE              # MIT License
└── README.md
```

---

## Quick Overview

1. **Wire the hardware** (Camera Module 3 + Adafruit SHT45 + Waveshare SIM868; optional AudioMoth)
2. **Flash the microSD card** using `flash_tui` (sets up Wi-Fi, Ethernet, user, and SSH automatically), or write a plain OS with the official Raspberry Pi Imager and set it up by hand ([Step 2, Option B](#option-b--official-raspberry-pi-imager-plain-os-no-pre-configuration))
3. **Find the Raspberry Pi's IP address** (via Wi-Fi or direct RJ45 Ethernet cable)
4. **Deploy the Diagnosis Web Console** and open `http://<PI_IP>/` in your browser (home page, then the console)
5. *(Optional, for remote units)* **Tailscale** for private remote access, the **public HTTPS link** with login, and **automatic updates** from GitHub: see [SSH Keys & User Accounts](#ssh-keys--user-accounts-scripts-linuxmacos), [Public HTTPS](#optional--public-https-with-login-tailscale-funnel--caddy) and [Automatic Updates](#automatic-updates-push--pi-updates-itself)

**Power matters.** Use a proper 5.1 V / 3 A supply on a short, thick cable, plugged straight into a wall socket (not a laptop port or power strip). A weak supply makes the Pi reset when the camera or modem starts (see [Quick Troubleshooting](#quick-troubleshooting)), and an abrupt power cut can corrupt files on the SD card. Run `sudo poweroff` and wait for the green LED to stop before unplugging.

**Secrets.** This repository is public. Never commit the project server address, the upload token, passwords or `client.json`.

---

## Step 1 — Hardware Connections (Power OFF the Pi First!)

Always run `sudo poweroff` and unplug USB-C power before plugging/unplugging ribbon cables or GPIO wires.

### 1.1 Raspberry Pi Camera Module 3 (NoIR / Standard)
- Plug the ribbon cable into the **CAMERA** slot (between HDMI and the 3.5 mm audio jack — **not** the DISPLAY slot).
- Silver contacts face the **HDMI ports**; blue backing faces the **Ethernet/USB ports**.

### 1.2 Adafruit SHT45 Temperature & Humidity Sensor (4 Wires to Pi GPIO)

| SHT45 Pin | Qwiic Cable Color | Raspberry Pi 4 Physical Pin | Signal |
|---|---|---|---|
| **`VIN`** | Red | **Pin 1** (`3.3V`) | Power *(leave `3Vo` empty)* |
| **`GND`** | Black | **Pin 6** or **Pin 9** (`GND`) | Ground |
| **`SDA`** | Blue | **Pin 3** (`GPIO 2 / SDA1`) | I2C Data |
| **`SCL`** | Yellow | **Pin 5** (`GPIO 3 / SCL1`) | I2C Clock |

### 1.3 Waveshare SIM868 GSM/GPRS/GNSS HAT (USB Mode — Do NOT Stack on GPIO!)
> **Important:** Use only the **SIM868 HAT** (with micro-USB port + GSM & GPS antennas). Do **not** use spare R800C modules, and do **not** stack the SIM868 on top of the 40-pin header (those pins are needed for the SHT45 and thermal camera).

1. Put **both yellow jumper caps** in **Position `A`** (top two rows: `USB ↔ SIM868`).
2. Insert an active **2G-capable SIM card** (Standard/Mini-SIM frame, **SIM PIN disabled** beforehand in a phone).
3. Screw on both the **GSM antenna** and **GPS antenna** (ceramic square facing upward).
4. Plug the short micro-USB **data** cable from the HAT's `USB TO UART` port into a **blue USB 3.0 port** on the Pi 4 (the black USB 2.0 ports do not work reliably with this board).
5. Place the HAT beside the Pi. After powering the Pi on, if the HAT's `NET` LED is not blinking, press and hold the HAT's **`PWRKEY`** button for ~2 seconds.

### 1.4 AudioMoth 1.2.0 Acoustic / Ultrasonic Logger
- **What it captures:** Full-spectrum audio up to **384 kHz** — including **ultrasonic rodent vocalizations (20–90 kHz)**, footsteps/gnawing, and ambient bioacoustics alongside the camera.
- **How to connect for USB diagnostics:** Slide the side switch to **`USB/OFF`** (middle position) and connect a USB-A to micro-USB **data cable** to the Raspberry Pi 4.
- **In the field:** Insert a microSD card + 3× AA batteries and switch to **`DEFAULT`** (continuous) or **`CUSTOM`** (scheduled) — it runs standalone inside its waterproof case.

---

## Step 2 — Flash the microSD Card (`flash_tui`)

Two ways to get the OS onto the card: **Option A**, `flash_tui` below (writes the OS *and* the user, SSH and Wi-Fi settings), or **[Option B](#option-b--official-raspberry-pi-imager-plain-os-no-pre-configuration)**, the official Raspberry Pi Imager writing a plain OS with no configuration, which you then set up by hand.

### Prerequisites on Your Computer
- Install [Rust](https://rustup.rs/) (`cargo` and `rustc`)
- Download **Raspberry Pi OS Lite (64-bit, Trixie or Bookworm)** `.img.xz` and place it inside the `images/` folder.

### Build & Run `flash_tui`

#### Windows (Open **PowerShell as Administrator**)
```powershell
cd flash_tui
cargo build --release
.\target\release\flash_tui.exe
```

#### macOS / Linux
```bash
cd flash_tui
cargo build --release
sudo ./target/release/flash_tui
```

### Inside the TUI Wizard
1. **Image**: Select the `[COMPATIBLE]` Raspberry Pi OS Lite image (`↑`/`↓`, then `Enter`). Incompatible archives (like `.tar.gz`) are automatically blocked.
2. **Drive**: Select your removable microSD card reader (`r` to refresh, `Enter`). Internal system drives are hidden for safety.
3. **Account**: Set your SSH **username** (e.g. `rodentcam`), **password**, **hostname** (e.g. `raspbpi4`), Wi-Fi country (`LK`), and timezone (`Asia/Colombo`).
4. **Wi-Fi**: Press **`a`** to add Wi-Fi networks (SSID + password), or press **`i`** to auto-import saved Wi-Fi networks (Linux & Windows). **Ethernet (`eth0` DHCP) is always enabled automatically.**
5. **Confirm**: Type **`YES`** and press `Enter`. Wait until the progress bar prints **`DONE!`** before unplugging the card.

Insert the microSD card into the Pi 4, power it on, and wait **60–90 seconds** on the very first boot.

### Option B — Official Raspberry Pi Imager (plain OS, no pre-configuration)

Use this if you prefer the official installer, cannot build `flash_tui`, or are following the standard Raspberry Pi instructions. You write the OS **without any settings** and do what `flash_tui` would have done by hand. The rest of this README (Steps 3 onwards) is the same.

**1. Write the card**
1. Install [Raspberry Pi Imager](https://www.raspberrypi.com/software/) (`brew install --cask raspberry-pi-imager` on macOS).
2. **Device**: Raspberry Pi 4. **OS**: *Raspberry Pi OS Lite (64-bit)*, the latest release (this project runs on Debian 13 "Trixie"). **Storage**: your microSD card (check its size so you do not erase another disk).
3. When Imager offers to **customise** the OS (hostname, user, Wi-Fi, SSH), choose **No / skip**. That writes a plain OS with no user, no Wi-Fi and SSH off.
4. Write, wait for the **verification to finish**, and eject. Use a reader plugged straight into the computer; a flaky reader or hub gives "storage device not responding" errors mid-write.

**2. First boot of a plain image**
A plain image has no user and no SSH, so you must create them once. Pick one:

- **Monitor and keyboard (simplest, most reliable)**: connect micro-HDMI and a USB keyboard, power on, and follow the on-screen first-boot dialog to create a username and password. Then run `sudo systemctl enable --now ssh` (or `sudo raspi-config` → Interface Options → SSH) and `ip -br addr` to see the address. Use Ethernet for this first boot (DHCP works with no setup).
- **Headless, by editing the card**: after writing, the `bootfs` partition appears on your computer. Raspberry Pi OS Trixie configures itself on first boot from cloud-init files there. Put in `user-data` (replace the values; the hash comes from `openssl passwd -6 'your-password'`):
  ```yaml
  #cloud-config
  hostname: sl-01
  manage_etc_hosts: true
  timezone: Asia/Colombo
  enable_ssh: true
  ssh_pwauth: true
  users:
    - name: sentinel
      groups: [adm, dialout, audio, users, sudo, video, plugdev, input, gpio, spi, i2c, netdev, render]
      shell: /bin/bash
      sudo: ALL=(ALL) NOPASSWD:ALL
      lock_passwd: false
      passwd: "<paste the $6$... hash>"
  runcmd:
    - systemctl enable --now avahi-daemon
    - systemctl enable --now ssh
  ```
  and leave `network-config` as it is (Ethernet DHCP). This is the same structure `flash_tui` writes (see `render_user_data` in `flash_tui/src/config.rs`, which has unit tests); the hand-typed version has **not** been field-tested, so if the Pi does not appear on the network after a few minutes, use the monitor-and-keyboard route and look at `cloud-init status --long`. Indentation matters in YAML, and the file must start with `#cloud-config`.

**3. What `flash_tui` sets up, and the manual equivalent** (run on the Pi after your first login, or from your computer over SSH)

| `flash_tui` does | By hand |
|---|---|
| Creates the user with sudo and hardware groups | The first-boot dialog, or `scripts/create_pi_user.sh <admin>@<pi> <user>` (adds `video`, `dialout`, `gpio`, `i2c`, `spi`, `plugdev`, `netdev`, … and your SSH key) |
| Turns SSH on, installs your public key | `sudo systemctl enable --now ssh`, then `scripts/setup_ssh_key.sh <user>@<pi> <alias>` |
| Sets the hostname | `scripts/setup_unit.sh <user>@<pi> sl-01` (also keeps it across reboots and fixes locale warnings), or `sudo hostnamectl set-hostname sl-01` |
| Sets the time zone | `sudo timedatectl set-timezone Asia/Colombo` |
| Wi-Fi country and networks | `sudo raspi-config nonint do_wifi_country LK`, then `sudo nmcli device wifi connect "<SSID>" password "<password>"` (repeat for each network; they are all remembered). Ethernet needs nothing. |
| Enables `.local` name lookup | `sudo systemctl enable --now avahi-daemon` |

**4. Hardware settings the console needs** (not done by either installer)
- Enable I2C for the SHT45: `sudo raspi-config nonint do_i2c 0`, then `sudo reboot`.
- Update the OS first: `sudo apt update && sudo apt full-upgrade -y`.
- Optional: `scripts/setup_unit.sh <user>@<pi> <device-id> --tailscale` to install Tailscale for remote access.

Then continue with [Step 3](#step-3--connect-to-the-pi--find-its-ip-address) to find the Pi and [Step 4](#step-4--deploy-the-hardware-diagnosis-console-camera_web) to deploy the console. Do not skip a safe shutdown (`sudo poweroff`) before removing power, whichever way the card was written.

---

## Step 3 — Connect to the Pi & Find Its IP Address

You can connect either over **Wi-Fi** or with a **direct RJ45 Ethernet cable** between your computer and the Pi. The only difference is the **IP address** you use.

### Option A — Over Wi-Fi (Recommended for Daily Use)
Make sure your computer and the Pi are on the **same Wi-Fi network** (for example, your home Wi-Fi or your phone's hotspot).

1. **Try the hostname first** (works automatically on most networks):
   ```bash
   ssh rodentcam@raspbpi4.local
   ```
   *(Replace `rodentcam` and `raspbpi4` with the username/hostname you picked in Step 2.)*

2. **If `.local` says "Could not resolve hostname", find the Pi's IP address:**
   - **Windows (PowerShell):**
     ```powershell
     # If you know the hostname:
     ping -4 raspbpi4.local

     # If you forgot the hostname, find the Pi's IP in arp -a, then reverse-lookup its hostname:
     arp -a
     ping -a -n 1 192.168.1.21
     # Or check using PowerShell DNS lookup:
     [System.Net.Dns]::GetHostEntry("192.168.1.21").HostName
     ```
     *(Tip: If you're using a phone hotspot, open **Hotspot → Connected Devices** on your phone to see the Pi's hostname and IP immediately. You can also check `bootfs\user-data` on the microSD card in Notepad to see the exact `hostname:` you set.)*
   - **macOS (Terminal):**
     ```bash
     dns-sd -B _workstation._tcp local
     ping -c 1 raspbpi4.local
     ```
   - **Linux (Terminal):**
     ```bash
     avahi-resolve -4 -n raspbpi4.local
     # Or browse all mDNS devices if you forgot the hostname:
     avahi-browse -rt _workstation._tcp
     ```
3. Connect with the IP you found (e.g. `192.168.1.21`):
   ```bash
   ssh rodentcam@192.168.1.21
   ```

#### How to switch or add a new Wi-Fi network later (on the Pi)
Once connected via SSH (over Wi-Fi or RJ45 cable), run:
```bash
sudo nmcli device wifi list
sudo nmcli device wifi connect "NEW_WIFI_NAME" password "NEW_WIFI_PASSWORD"
```
Check the Pi's new Wi-Fi IP anytime with:
```bash
hostname -I
```

---

### Option B — Direct RJ45 Ethernet Cable (When Campus/Office Wi-Fi Is Slow or Blocks SSH)

Plug a standard RJ45 Ethernet cable directly between your computer and the Raspberry Pi 4, then turn on **Internet Sharing** on your computer so it gives the Pi an IP address automatically:

#### On Windows (10 / 11)
1. Press `Win + R`, type **`ncpa.cpl`**, and press Enter.
2. Right-click your **Wi-Fi** adapter → **Properties** → **Sharing** tab.
3. Check **"Allow other network users to connect through this computer's Internet connection"**.
4. Under *Home networking connection*, select **Ethernet** → click **OK**.
5. Wait ~15 seconds, then open **PowerShell** and find the Pi's IP (Windows ICS always uses **`192.168.137.x`**):
   ```powershell
   arp -a | findstr 192.168.137
   ```
   Look for the dynamic IP other than `192.168.137.1` and `192.168.137.255` (for example **`192.168.137.50`**).
6. **Find the Pi's hostname on Windows (over the RJ45 cable or Wi-Fi):**
   ```powershell
   # Reverse-lookup the hostname from the IP you found above:
   ping -a -n 1 192.168.137.50
   # Example output: "Pinging raspbpi4.mshome.net [192.168.137.50] ..."
   ```
   Or list **every connected device's IP + hostname** on the RJ45 cable automatically in PowerShell:
   ```powershell
   arp -a | Select-String "192\.168\.137\.\d+" | ForEach-Object {
     $ip = ($_ -split "\s+")[1]
     if ($ip -ne "192.168.137.1" -and $ip -ne "192.168.137.255") {
       $name = try { [System.Net.Dns]::GetHostEntry($ip).HostName } catch { "(unknown)" }
       "$ip  ->  $name"
     }
   }
   ```
   *(Windows Internet Sharing automatically registers the Pi as `<hostname>.mshome.net`, so both `192.168.137.50` and `raspbpi4.mshome.net` work!)*
7. Test SSH:
   ```powershell
   ssh rodentcam@192.168.137.50
   ```
   *(When finished using the cable later, uncheck the Sharing box in step 3 if you want to plug into normal office Ethernet.)*

#### On macOS
1. Open **System Settings → General → Sharing → Internet Sharing**.
2. Set **Share your connection from:** `Wi-Fi` → **To computers using:** `Ethernet` / `USB LAN`, and toggle **Internet Sharing ON**.
3. Wait ~15 seconds, then run in Terminal (macOS ICS uses **`192.168.2.x`**):
   ```bash
   arp -a | grep 192.168.2.
   ```
4. SSH to the Pi's IP (e.g. `ssh rodentcam@192.168.2.2`).

#### On Linux (NetworkManager)
1. Create the manual sharing profile once (safe on campus LANs because `autoconnect` is `no`):
   ```bash
   nmcli connection add type ethernet ifname enp3s0 con-name "Pi-Ethernet-Share" \
     ipv4.method shared ipv6.method ignore connection.autoconnect no
   ```
   *(Check your Ethernet interface name with `nmcli device status` if it isn't `enp3s0`.)*
2. Turn sharing **ON** whenever the RJ45 cable is plugged into the Pi:
   ```bash
   nmcli connection up Pi-Ethernet-Share
   ```
3. Wait ~10 seconds and find the Pi's IP (Linux shared mode uses **`10.42.0.x`**, e.g. `10.42.0.70`):
   ```bash
   ip neigh show dev enp3s0
   ```
4. SSH to that IP:
   ```bash
   ssh rodentcam@10.42.0.70
   ```
5. Turn sharing **OFF** when done:
   ```bash
   nmcli connection down Pi-Ethernet-Share
   ```

> **Switching between Wi-Fi and RJ45 Cable:** Nothing needs to be reconfigured on the Pi! Only the **IP address** changes:
> - **Wi-Fi IP** (e.g. `192.168.1.21`) → open `http://192.168.1.21/`
> - **Windows RJ45 IP** (e.g. `192.168.137.50`) → open `http://192.168.137.50/`
> - **Linux RJ45 IP** (e.g. `10.42.0.70`) → open `http://10.42.0.70/`
>
> *(Append `/console` or `/diagnosis` to jump straight to the diagnosis console.)*

---

### SSH Keys & User Accounts (`scripts/`, Linux/macOS)

Two helper scripts run on **your computer** and set things up on the Pi over SSH.

**Passwordless SSH login** — creates `~/.ssh/id_ed25519` if missing, copies it to the Pi (asks for the Pi password once) and adds a shortcut to `~/.ssh/config`:
```bash
cd scripts
./setup_ssh_key.sh rodentcam@192.168.1.11 sl-01
ssh sl-01        # from now on, no password
```

**Create (or update) a user** with the groups a unit needs (`video` camera, `dialout` SIM868 modem, `gpio`/`i2c`/`spi` sensors, plus `sudo` unless `--no-sudo`) and install your SSH key for it. Run it through any existing admin login:
```bash
./create_pi_user.sh rodentcam@192.168.1.11 sentinel      # asks for the new password twice
./create_pi_user.sh sl-01 viewer --no-sudo               # user without admin rights
```
The new password is hashed on your computer, so it never appears on a command line or in the Pi's logs. Running the script again for an existing user updates its groups, password and key. For automation, set `PI_USER_PASSWORD` (and `ADMIN_SUDO_PASSWORD` if the admin's `sudo` asks for one).

**Prepare the unit (hostname, locale, optional Tailscale)** — sets the hostname to the device ID and keeps it across reboots (cloud-init would otherwise reset it from `user-data`), installs the `en_US.UTF-8` locale so SSH from macOS stops printing locale warnings, and with `--tailscale` joins your tailnet with Tailscale SSH (it prints a link to approve the Pi):
```bash
./setup_unit.sh sentinel@192.168.1.11 sl-01 --tailscale
ssh sentinel@sl-01           # from anywhere, once your computer is on the same tailnet
```
Tailscale remote access needs normal internet on the Pi (Ethernet/Wi-Fi); it does not work over the SIM868 2G link. In the Tailscale admin console, use **Disable key expiry** on each unit so it does not drop off after 180 days.

**Removing the old account afterwards:** the diagnosis services run as the user that deployed them. Before deleting that user, re-run the Step 4 deploy as the new user (it rewrites `User=` in both services), or point the services at the new user by hand:
```bash
sudo sed -i 's/^User=rodentcam$/User=sentinel/; s/^Group=rodentcam$/Group=sentinel/' \
  /etc/systemd/system/rodentcam-web.service /etc/systemd/system/mediamtx.service
sudo chown -R sentinel:sentinel /var/lib/rodentcam
sudo systemctl daemon-reload
sudo rm -f /etc/sudoers.d/90-cloud-init-users   # old user's passwordless sudo rule
sudo userdel -r rodentcam
```

---

## Step 4 — Deploy the Hardware Diagnosis Console (`camera_web`)

The diagnosis console combines **MediaMTX** (~28 MB) and a single static **Go** binary (~6.2 MB with the entire HTML/CSS/JS UI embedded inside — **under 35 MB total** on the Pi).

### Prerequisite on Your Computer
- Install [Go 1.22+](https://go.dev/dl/) (the Pi itself does **not** need Go installed — your computer cross-compiles the ARM64 binary automatically!).
- **First-time install only:** the Pi needs internet access once so `install_on_pi.sh` can download MediaMTX (~28 MB) from GitHub. Future UI/code updates work completely offline over RJ45!

### Deploy from **Windows (PowerShell)**
Replace `rodentcam@192.168.137.50` with your Pi's actual username and IP (from Step 3), and optionally pass your SIM card's phone number:
```powershell
cd camera_web\deploy
.\deploy_to_pi.ps1 rodentcam@192.168.137.50
# Optional — customize the module SIM number displayed in the UI:
.\deploy_to_pi.ps1 rodentcam@192.168.137.50 -SimNumber "+94768728494"
```
*(If PowerShell says running scripts is disabled, run once: `Set-ExecutionPolicy -Scope CurrentUser RemoteSigned`.)*

### Deploy from **Linux or macOS**
```bash
cd camera_web/deploy
./deploy_to_pi.sh rodentcam@10.42.0.70
# Optional — customize the module SIM number:
./deploy_to_pi.sh rodentcam@10.42.0.70 +94768728494
```

### Enable Mode Switch, Auto-Updates, Watchdog & Persistent Logs (Recommended for Field Units)
`deploy_to_pi` installs `mediamtx` and `rodentcam-web`. To also install `rodentcam-mode`, automatic GitHub updates (`rodentcam-update`), the 15 s hardware watchdog, and persistent logs on a new unit (once; afterwards it updates itself from `main`):
```bash
# From the repo root on your computer (Linux/macOS):
scripts/package-pi.sh dist
scp dist/rodentcam-pi-arm64.tar.gz sentinel@<pi>:/tmp/
ssh -t sentinel@<pi> 'tar -xzf /tmp/rodentcam-pi-arm64.tar.gz -C /tmp && sudo /tmp/rodentcam-pi/bin/rodentcam-update --file /tmp/rodentcam-pi-arm64.tar.gz'
```

### Open the Dashboard
In any browser (laptop or phone on the same network), open:
- **`http://<PI_IP>/`** — **Home page** with live status cards for both systems (for example `http://10.42.0.70/`, `http://192.168.137.50/`, or `http://raspbpi4.local/`)
- **`http://<PI_IP>/console`** (or `/diagnosis`) — **Diagnosis Console**
- **`http://<PI_IP>/monitor`** — **Rodent-client dashboard**

---

### Optional — Public HTTPS with Login (Tailscale Funnel + Caddy)

Your ISP may use carrier-grade NAT (router WAN address in `100.64.0.0/10`), so router port forwarding cannot make the Pi public. Tailscale Funnel can, and Caddy terminates TLS on the Pi.

1. **Turn on the login** (otherwise the public console is open to anyone): set a username/password for `rodentcam-web`:
   ```bash
   sudo mkdir -p /etc/systemd/system/rodentcam-web.service.d
   printf '[Service]\nEnvironment=RODENTCAM_USER=admin\nEnvironment=RODENTCAM_PASSWORD=change-me\n' | \
     sudo tee /etc/systemd/system/rodentcam-web.service.d/password.conf >/dev/null
   sudo chmod 600 /etc/systemd/system/rodentcam-web.service.d/password.conf
   sudo systemctl daemon-reload && sudo systemctl restart rodentcam-web
   ```
   The console then shows a **sign-in page** and a **Log out** button. Sessions are JWT cookies (12 h, HttpOnly, SameSite=Strict, Secure over HTTPS); 5 wrong passwords lock logins for 2 minutes.
2. **Install Caddy** (official repo, latest stable): see <https://caddyserver.com/docs/install#debian-ubuntu-raspbian>.
3. **Let Caddy use the Tailscale certificate, and configure it** with [`camera_web/deploy/caddy/Caddyfile`](camera_web/deploy/caddy/Caddyfile):
   ```bash
   echo TS_PERMIT_CERT_UID=caddy | sudo tee -a /etc/default/tailscaled && sudo systemctl restart tailscaled
   HOST=$(tailscale status --json | python3 -c 'import json,sys;print(json.load(sys.stdin)["Self"]["DNSName"].rstrip("."))')
   echo "RODENTCAM_PUBLIC_HOST=$HOST" | sudo tee /etc/default/caddy
   sudo mkdir -p /etc/systemd/system/caddy.service.d
   printf '[Service]\nEnvironmentFile=/etc/default/caddy\n' | sudo tee /etc/systemd/system/caddy.service.d/env.conf >/dev/null
   sudo cp camera_web/deploy/caddy/Caddyfile /etc/caddy/Caddyfile
   sudo install -d -o caddy -g caddy /var/log/caddy
   sudo systemctl daemon-reload && sudo systemctl enable --now caddy && sudo systemctl restart caddy
   ```
4. **Publish through Funnel** (Funnel must be allowed for the device in the Tailscale admin console):
   ```bash
   sudo rodentcam-mode public on     # persists across reboots; prints the https://<name>.ts.net URL
   ```
   Or manage Funnel manually with `sudo tailscale funnel --bg --tcp=443 tcp://127.0.0.1:8443` and `tailscale funnel status`. Turn it off with `sudo rodentcam-mode public off` (or `sudo tailscale funnel --tcp=443 off`).

**Rodent-client dashboard (second public address).** `rodentcam-mode public on` also publishes its dashboard on **port 8443**: `https://<name>.ts.net:8443/` (Funnel only allows 443, 8443 and 10000). Its Config tab shows the project server address and upload token, so Caddy only lets requests through that carry a **console login** (`forward_auth` against `/api/me`): sign in at `https://<name>.ts.net/` first, then open the :8443 address; Rodent-client then asks for its own dashboard password too. Turn both addresses off with `sudo rodentcam-mode public off`.

Anyone with the link can reach the sign-in page, and a signed-in user can watch the camera, see GPS, send SMS (SIM credit) and delete recordings — use a strong password.

---

## Step 5 — What You Can Check in `/console` (`/diagnosis`)

1. **Camera Tab (Camera Module 3)**:
   - Low-latency hardware H.264 **WebRTC** live viewfinder
   - **Camera ON / OFF**, **HDR** quick toggle, **3×3 Grid**, **Focus Brackets**, **Fullscreen**
   - **PHOTO** mode (instant JPEG snapshot + thumbnail preview) and **VIDEO** mode (space-saving H.264 `.mp4` recording + live timer)
   - Full controls: Autofocus (`AF-C` / `AF-S` / `MF` manual focus slider), AF range/speed, exposure, shutter, gain, AWB, brightness, contrast, saturation, sharpness, flip, resolution, FPS, bitrate, and Clips download/delete.
2. **Temp Sensor Tab (Adafruit SHT45)**:
   - Pure-Go `/dev/i2c-1` (`0x44`) driver with CRC-8 verification
   - Live **Temperature (°C)**, **Humidity (%)**, **Dew Point (°C)**, Min/Max stats, and a 2-second updating trend chart.
3. **GSM & GPS Tab (Waveshare SIM868)**:
   - Live 2G signal strength (`CSQ 0–31` & dBm; protocol target is `≥ 10`), carrier, registration status, SIM readiness, model, IMEI, and module SIM number.
   - Live **GPS coordinates (WGS-84)** pinned on **OpenStreetMap**, with satellite count, altitude, HDOP, UTC time, and 1-click coordinate copy.
   - **SMS Diagnostic Test**: enter a phone number + message (**capped at 20 words** on both UI and backend) and send a real SMS through the SIM868.
4. **AudioMoth Tab (AudioMoth 1.2.0)**:
   - Pure-Go `/dev/hidraw*` USB HID driver (Open Acoustic Devices protocol): reads **Hardware UID**, **Firmware Version & Name**, **Battery / USB Power Voltage**, and **Internal RTC Clock & Drift**.
   - **Sync Clock & Blink LED** button sets the AudioMoth's internal RTC to the Pi's UTC clock and physically blinks the green LED on the board to confirm communication.
   - **USB Microphone Capture Test**: automatically activates if flashed with `AudioMoth-USB-Microphone` firmware (records a 4 s WAV sample, plots waveform + Peak/RMS dBFS, and plays back in browser).
5. **System Tab** (Dashboard · Logs · Config):
   - **Dashboard**: the mode switch ("Both systems running" / "Smooth video only"), **Raspberry Pi health** (CPU %, temperature, clock, memory, load, uptime, storage per filesystem, power / throttling status, 15-minute trend lines), all services with start-on-boot state, Rodent-client's upload queue and GSM signal, latest captures, the **Updates** card (installed vs. latest version, last and next check) and the remote-access addresses.
   - **Logs**: the journal of each service (console, MediaMTX, Caddy, Rodent-client recorder / uploader / dashboard, Tailscale) and Rodent-client's own log, 50–1000 lines with auto-refresh.
   - **Config**: console options (SIM number, modem device, I2C bus and SHT45 address, Rodent-client folder and URL, camera auto-on), saved to `console.json`; the console restarts to apply them.

**Home page (`/`)** shows a card per system with live status. The Camera tab shows a **live preview from the Rodent-client recorder** (about 1 frame per second) while the recorder owns the camera.

---

## Automatic Updates (push → Pi updates itself)

Releases are built by [`.github/workflows/pi-release.yml`](.github/workflows/pi-release.yml) with `scripts/package-pi.sh` (console binary, mode switch, systemd units, AudioMoth udev rule, updater), batched to save build time:

- **Every 15 min** GitHub checks whether `main` moved since the last release. If it did, it builds the **newest `main` once** (it already contains every queued change) and publishes it as the rolling **`pi-latest`** release; if not, it stops after a couple of API calls.
- **Critical fixes**: put `[critical]` (or `[urgent]`) in a commit message and the push is built and published **right away**; the release is marked critical.
- **Pull requests** run the same tests and build, without publishing.

Each Pi runs `rodentcam-update` **90 s after boot and every 15 min**: if `pi-latest` is newer than `/etc/rodentcam/version`, it downloads the bundle, checks its SHA-256, installs it and restarts the console. If the new console does not answer within ~30 s, the previous binary is restored. The current mode and public-link setting are kept. The console's **System → Dashboard → Updates** card shows the installed and latest version, the last result and the next check.

```bash
rodentcam-update --check          # installed vs. latest version
sudo rodentcam-update             # update now
sudo rodentcam-update --force     # reinstall the latest
journalctl -u rodentcam-update -n 30
```

**First install on a unit** (once; afterwards it updates itself): build the bundle and install it from your computer:
```bash
scripts/package-pi.sh dist
scp dist/rodentcam-pi-arm64.tar.gz sentinel@<pi>:/tmp/
ssh -t sentinel@<pi> 'tar -xzf /tmp/rodentcam-pi-arm64.tar.gz -C /tmp && sudo /tmp/rodentcam-pi/bin/rodentcam-update --file /tmp/rodentcam-pi-arm64.tar.gz'
```

The bundle also turns on the Pi's **hardware watchdog** (a frozen system is rebooted after ~15 s; a hung shutdown is forced after 2 min) and **persistent logs** (`journalctl -b -1` shows the boot before a crash; capped at 200 MB). There is deliberately no "reboot when offline" rule, because field units run without internet.

To pause automatic updates on a unit: `echo ENABLED=0 | sudo tee /etc/rodentcam/update.conf`.

Anyone who can push to `main` can change what runs on the Pis, so keep `main` protected and changes reviewed.

---

## Pages and Addresses

One device, one name (`<device>.<tailnet>.ts.net` over Tailscale), two systems separated by port:

| Address | What |
|---|---|
| `/` | **Home page**: a card per system with live status (needs the console login) |
| `/console` (= `/diagnosis`) | Diagnosis console: camera, GPS/SMS, sensors, AudioMoth, System tab |
| `/monitor` | Rodent-client's dashboard. Redirects to `https://<name>:8443/` through the public link, or `http://<host>:8080/` on the tailnet/LAN |
| `/login`, `/api/logout` | Sign in / out |

Tailscale gives each device a single name, so sub-names such as `console.<device>…` are not possible; the public Funnel link can use ports 443, 8443 and 10000. A custom domain (for example `rodentcam.example.org`) needs a domain you own, e.g. via a Cloudflare Tunnel.

---

## Running Both Systems at Once (console + Rodent-client)

The camera and the SIM868 modem can each be used by only one process, so the console and Rodent-client used to need a mode switch. With a Rodent-client that supports the two opt-in settings below (our fork: <https://github.com/Kenura-R-Gunarathna/Rodent-client>, branch `feat/shared-camera-modem`) they run together:

- **Camera**: Rodent-client's recorder keeps the camera and writes its newest frame to `/run/rodent-client/preview.jpg` (`recording.preview_path`, tmpfs, about once a second). The console's Camera tab shows that frame instead of opening the camera. Full-speed WebRTC video is only available in "Smooth video only" mode, which pauses recording.
- **Modem**: the uploader holds an `flock` on `/run/rodent-client/modem.lock` (`modem_lock_path`) only while it is working and releases it for its idle sleep; the console takes the same lock for its short signal / GPS / SMS commands and shows "modem busy: uploading" with the last values while an upload runs. A missing lock file (original Rodent-client) falls back to staying off the modem while the uploader runs.

`sudo rodentcam-mode monitoring` ("Both systems running" in the System tab) writes both settings into Rodent-client's `client.json` and restarts it if they changed. Both settings default to off in Rodent-client, so a unit that does not run the console behaves as before. Starting this mode starts uploading to the project server, so confirm the unit's server folder with the maintainer first. Not yet verified on hardware: interleaving of console commands with a live upload, and the preview rate under motion-detection load.

---

## Quick Troubleshooting

| Problem | Fix |
|---|---|
| `WARNING: REMOTE HOST IDENTIFICATION HAS CHANGED!` on SSH | Happens after re-flashing the SD card. Run `ssh-keygen -R <PI_IP>` on your computer, then SSH again. |
| Linux RJ45 stops working after Pi reboot / cable wiggle | NetworkManager fell back to `Wired connection 1`. Re-run `nmcli connection up Pi-Ethernet-Share`. |
| Temp Sensor shows `open /dev/i2c-1: no such file` | Enable I2C (`sudo raspi-config nonint do_i2c 0`) and reboot the Pi once (`sudo reboot`). |
| GSM shows `No AT response` or `/dev/ttyUSB0` missing | Check SIM868 jumpers are on **Position A**, cable is in a **blue USB 3.0 port** (data cable, not charge-only), and press **`PWRKEY`** for 2 seconds. |
| GPS stays on `ACQUIRING` | Cold start takes 1–3 minutes. Place the GPS ceramic antenna facing upward near a window or outdoors. |
| Check service logs on the Pi | `sudo journalctl -u rodentcam-web -u mediamtx -n 50` |
| Another camera program (e.g. the Rodent-client recorder) fails with "camera in use", or the console says "Camera in use by Rodent-client" | Only one process can hold the camera. Use the **System → Dashboard** mode buttons or `sudo rodentcam-mode monitoring` (both systems; console shows a preview) / `sudo rodentcam-mode demo` (console only, smooth video). |
| GSM tab says "Modem busy: Rodent-client is uploading" | Normal during an upload: the console waits for Rodent-client's modem lock, shows the last values and refreshes when the upload ends. The SMS test is refused meanwhile so an upload is never corrupted. |
| The Pi resets every ~30 s soon after boot; kernel log shows `Undervoltage detected!`; `vcgencmd get_throttled` is not `0x0` | Power. The camera or modem start draws a burst that a weak supply or thin cable cannot hold. Use the official 5.1 V / 3 A supply (or a plain 5 V / 3 A charger, not a PD / fast-charge one), a short thick cable, a wall socket; try without the SIM868 to confirm. Persistent logs are on: `journalctl -b -1` shows the boot before a reset. |
| After a power cut: empty files, `git fsck` errors, a Python module that imports "empty" | An abrupt cut can leave zero-length or truncated files on the SD card. Delete the `__pycache__` folders; for a git checkout remove the empty objects under `.git/objects`, `git fetch`, then `git reset --hard origin/<branch>` (ignored runtime files such as `client.json` are not touched). Always `sudo poweroff` before unplugging. |
| Pi seems offline after you moved to another network | Tailscale is blocked on some networks (e.g. campus Wi-Fi: `controlplane.tailscale.com` answers "connection reset"), and the home LAN address is not visible from elsewhere. Switch to phone data or use the public link. Check `tailscale status` and `tailscale netcheck`. |
| `Funnel is enabled, but the list of allowed nodes in the tailnet policy file does not include the one you are using` | The device carries a Tailscale tag (it then shows as `tagged-devices`). Approve Funnel for it with the link printed by `tailscale funnel`, or add a `funnel` node attribute for the tag in the tailnet policy. |
| Map tiles show "403 Access blocked / not following the tile usage policy" | OpenStreetMap needs a Referer. The page and Caddy now send the origin (`Referrer-Policy: strict-origin-when-cross-origin`); `no-referrer` breaks the map. |
| Login says "too many failed logins" | 5 wrong passwords in 5 minutes lock all logins for 2 minutes. Wait, then sign in again. |
| The Updates card shows an old version, or "paused" | Auto-update is off on that unit (`/etc/rodentcam/update.conf` contains `ENABLED=0`) or the Pi cannot reach GitHub. `rodentcam-update --check`, `journalctl -u rodentcam-update`; re-enable with `sudo rm /etc/rodentcam/update.conf`. |

---

## Running Unit Tests

```bash
# Rust flash_tui tests
cd flash_tui && cargo test

# Go camera_web tests: camera, SHT45, SIM868 + modem lock, AudioMoth, pipeline view,
# Pi health parsers, login/JWT, mode switch, config, home routes
cd ../camera_web && go vet ./... && go test ./...

# Shell scripts: syntax check
for f in ../scripts/rodentcam-mode ../scripts/package-pi.sh ../scripts/pi-update/*; do bash -n "$f"; done
```

GitHub Actions runs `go vet` and `go test ./...` and builds the Pi bundle on every pull request. Hardware behaviour (camera, modem, I2C, power) can only be checked on a Pi: say what you ran and what still needs a device.

## License

This project is licensed under the [MIT License](LICENSE).
