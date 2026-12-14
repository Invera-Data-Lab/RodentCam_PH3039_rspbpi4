use crate::wifi::WifiNetwork;
use anyhow::{anyhow, Result};
use serde::Serialize;
use std::collections::BTreeMap;
use std::fs;
use std::path::PathBuf;

#[derive(Debug, Clone)]
pub struct PiConfig {
    pub username: String,
    pub password: String,
    pub hostname: String,
    pub wifi_country: String,
    pub timezone: String,
    pub include_ssh_key: bool,
    pub ssh_pubkey: Option<String>,
    pub wifi_networks: Vec<WifiNetwork>,
}

pub fn validate_username(name: &str) -> Result<()> {
    if name.is_empty() || name.len() > 32 {
        return Err(anyhow!("Username must be 1-32 characters."));
    }
    if name == "root" {
        return Err(anyhow!("Username cannot be 'root'."));
    }
    let mut chars = name.chars();
    let first = chars.next().unwrap();
    if !first.is_ascii_lowercase() {
        return Err(anyhow!("Username must start with a lowercase letter (a-z)."));
    }
    if !chars.all(|c| c.is_ascii_lowercase() || c.is_ascii_digit() || c == '-') {
        return Err(anyhow!(
            "Username may only contain lowercase letters, digits, and hyphens."
        ));
    }
    Ok(())
}

pub fn validate_hostname(host: &str) -> Result<()> {
    if host.is_empty() || host.len() > 63 {
        return Err(anyhow!("Hostname must be 1-63 characters."));
    }
    if host.starts_with('-') || host.ends_with('-') {
        return Err(anyhow!("Hostname cannot start or end with a hyphen."));
    }
    if !host
        .chars()
        .all(|c| c.is_ascii_lowercase() || c.is_ascii_digit() || c == '-')
    {
        return Err(anyhow!(
            "Hostname must use lowercase letters, digits, and hyphens only (no '.local')."
        ));
    }
    Ok(())
}

pub fn validate_country_code(code: &str) -> Result<()> {
    if code.len() != 2 || !code.chars().all(|c| c.is_ascii_alphabetic()) {
        return Err(anyhow!(
            "Wi-Fi country code must be a 2-letter ISO code (e.g. LK, US, GB)."
        ));
    }
    Ok(())
}

/// Resolve the invoking desktop user's home directory even when launched under `sudo`.
fn effective_user_home_dir() -> Option<PathBuf> {
    #[cfg(unix)]
    {
        if let Ok(sudo_user) = std::env::var("SUDO_USER") {
            if !sudo_user.is_empty() && sudo_user != "root" {
                if let Ok(c_user) = std::ffi::CString::new(sudo_user) {
                    unsafe {
                        let pw = libc::getpwnam(c_user.as_ptr());
                        if !pw.is_null() && !(*pw).pw_dir.is_null() {
                            let dir = std::ffi::CStr::from_ptr((*pw).pw_dir)
                                .to_string_lossy()
                                .into_owned();
                            if !dir.is_empty() {
                                return Some(PathBuf::from(dir));
                            }
                        }
                    }
                }
            }
        }
    }
    dirs::home_dir()
}

/// Detect an existing SSH public key on Linux, macOS, or Windows (`~/.ssh/id_ed25519.pub` or `id_rsa.pub`).
pub fn detect_local_ssh_pubkey() -> Option<(PathBuf, String)> {
    let home = effective_user_home_dir()?;
    let ssh_dir = home.join(".ssh");
    for name in ["id_ed25519.pub", "id_rsa.pub"] {
        let p = ssh_dir.join(name);
        if let Ok(content) = fs::read_to_string(&p) {
            let trimmed = content.trim().to_string();
            if !trimmed.is_empty() {
                return Some((p, trimmed));
            }
        }
    }
    None
}

/// Pure-Rust SHA-512 crypt hash (`$6$...`) accepted directly by Linux `chpasswd -e` / Raspberry Pi OS cloud-init.
pub fn hash_password_sha512(password: &str) -> Result<String> {
    let params = sha_crypt::Sha512Params::new(sha_crypt::ROUNDS_DEFAULT)
        .map_err(|e| anyhow!("Failed to create SHA-512 crypt params: {:?}", e))?;
    sha_crypt::sha512_simple(password, &params)
        .map_err(|e| anyhow!("Failed to hash password: {:?}", e))
}

#[derive(Serialize)]
struct NetplanRoot {
    network: NetplanBody,
}

#[derive(Serialize)]
struct NetplanBody {
    version: u8,
    renderer: String,
    ethernets: BTreeMap<String, NetplanEth>,
    #[serde(skip_serializing_if = "Option::is_none")]
    wifis: Option<BTreeMap<String, NetplanWifi>>,
}

#[derive(Serialize)]
struct NetplanEth {
    dhcp4: bool,
    optional: bool,
}

#[derive(Serialize)]
struct NetplanWifi {
    dhcp4: bool,
    optional: bool,
    #[serde(rename = "regulatory-domain")]
    regulatory_domain: String,
    #[serde(rename = "access-points")]
    access_points: BTreeMap<String, NetplanAp>,
}

#[derive(Serialize)]
struct NetplanAp {
    #[serde(skip_serializing_if = "Option::is_none")]
    password: Option<String>,
}

/// Generate a Netplan v2 `network-config` YAML file for Raspberry Pi OS Trixie (NetworkManager renderer).
/// Note: Netplan's NetworkManager backend on Trixie drops extra APs when multiple SSIDs are listed
/// under one `wlan0` block, so `network-config` configures `eth0` DHCP + regulatory domain (and
/// primary Wi-Fi if present), while ALL Wi-Fi networks are provisioned individually as NetworkManager
/// `.nmconnection` keyfiles via `user-data` `write_files:`.
pub fn render_network_config(cfg: &PiConfig) -> Result<String> {
    let mut ethernets = BTreeMap::new();
    ethernets.insert(
        "eth0".to_string(),
        NetplanEth {
            dhcp4: true,
            optional: true,
        },
    );

    let wifis = cfg.wifi_networks.first().map(|primary| {
        let mut aps = BTreeMap::new();
        let pw = if primary.password.is_empty() {
            None
        } else {
            Some(primary.password.clone())
        };
        aps.insert(primary.ssid.clone(), NetplanAp { password: pw });

        let mut map = BTreeMap::new();
        map.insert(
            "wlan0".to_string(),
            NetplanWifi {
                dhcp4: true,
                optional: true,
                regulatory_domain: cfg.wifi_country.to_uppercase(),
                access_points: aps,
            },
        );
        map
    });

    let root = NetplanRoot {
        network: NetplanBody {
            version: 2,
            renderer: "NetworkManager".to_string(),
            ethernets,
            wifis,
        },
    };

    let yaml = serde_yaml::to_string(&root)?;
    Ok(yaml)
}

#[derive(Serialize)]
struct CloudInitWriteFile {
    path: String,
    owner: &'static str,
    permissions: &'static str,
    content: String,
}

#[derive(Serialize)]
struct CloudInitUser {
    name: String,
    gecos: String,
    groups: Vec<&'static str>,
    sudo: &'static str,
    shell: &'static str,
    lock_passwd: bool,
    passwd: String,
    #[serde(skip_serializing_if = "Option::is_none")]
    ssh_authorized_keys: Option<Vec<String>>,
}

#[derive(Serialize)]
struct CloudInitUserData {
    hostname: String,
    manage_etc_hosts: bool,
    timezone: String,
    enable_ssh: bool,
    ssh_pwauth: bool,
    users: Vec<CloudInitUser>,
    #[serde(skip_serializing_if = "Vec::is_empty")]
    write_files: Vec<CloudInitWriteFile>,
    bootcmd: Vec<String>,
    runcmd: Vec<String>,
}

/// Deterministic RFC-4122 formatted UUID derived from an index and SSID.
fn deterministic_wifi_uuid(idx: usize, ssid: &str) -> String {
    let mut h1: u64 = 0xcbf29ce484222325;
    let mut h2: u64 = 0x84222325cbf29ce4;
    for b in format!("rodentcam-wifi-{}-{}", idx, ssid).bytes() {
        h1 ^= b as u64;
        h1 = h1.wrapping_mul(0x100000001b3);
        h2 = h2.wrapping_mul(0x100000001b3);
        h2 ^= (b as u64).rotate_left(3);
    }
    let mut bytes = [0u8; 16];
    bytes[..8].copy_from_slice(&h1.to_be_bytes());
    bytes[8..].copy_from_slice(&h2.to_be_bytes());
    bytes[6] = (bytes[6] & 0x0f) | 0x40; // version 4
    bytes[8] = (bytes[8] & 0x3f) | 0x80; // variant 1
    format!(
        "{:02x}{:02x}{:02x}{:02x}-{:02x}{:02x}-{:02x}{:02x}-{:02x}{:02x}-{:02x}{:02x}{:02x}{:02x}{:02x}{:02x}",
        bytes[0], bytes[1], bytes[2], bytes[3],
        bytes[4], bytes[5],
        bytes[6], bytes[7],
        bytes[8], bytes[9],
        bytes[10], bytes[11], bytes[12], bytes[13], bytes[14], bytes[15],
    )
}

fn render_nmconnection(idx: usize, net: &WifiNetwork) -> String {
    let uuid = deterministic_wifi_uuid(idx, &net.ssid);
    let mut out = format!(
        "[connection]\nid=wifi-{:02}-{}\nuuid={}\ntype=wifi\nautoconnect=true\n\n[wifi]\nmode=infrastructure\nssid={}\n",
        idx + 1,
        net.ssid.replace(['\n', '\r'], ""),
        uuid,
        net.ssid.replace(['\n', '\r'], ""),
    );
    if !net.password.is_empty() {
        out.push_str(&format!(
            "\n[wifi-security]\nkey-mgmt=wpa-psk\npsk={}\n",
            net.password.replace(['\n', '\r'], "")
        ));
    }
    out.push_str("\n[ipv4]\nmethod=auto\n\n[ipv6]\naddr-gen-mode=default\nmethod=auto\n\n[proxy]\n");
    out
}

/// Generate a `#cloud-config` `user-data` file compatible with Raspberry Pi OS Trixie.
pub fn render_user_data(cfg: &PiConfig, pass_hash: &str) -> Result<String> {
    let country = cfg.wifi_country.to_uppercase();
    let ssh_keys = if cfg.include_ssh_key {
        cfg.ssh_pubkey.as_ref().map(|k| vec![k.clone()])
    } else {
        None
    };

    let user = CloudInitUser {
        name: cfg.username.clone(),
        gecos: cfg.username.clone(),
        groups: vec![
            "adm", "dialout", "cdrom", "audio", "users", "sudo", "video", "games", "plugdev",
            "input", "gpio", "spi", "i2c", "netdev", "render", "lpadmin",
        ],
        sudo: "ALL=(ALL) NOPASSWD:ALL",
        shell: "/bin/bash",
        lock_passwd: false,
        passwd: pass_hash.to_string(),
        ssh_authorized_keys: ssh_keys,
    };

    let write_files: Vec<CloudInitWriteFile> = cfg
        .wifi_networks
        .iter()
        .enumerate()
        .map(|(idx, net)| CloudInitWriteFile {
            path: format!(
                "/etc/NetworkManager/system-connections/pi-wifi-{:02}.nmconnection",
                idx + 1
            ),
            owner: "root:root",
            permissions: "0600",
            content: render_nmconnection(idx, net),
        })
        .collect();

    // Use single shell command strings so PyYAML 1.1 never parses bare `on` as boolean `True`.
    let doc = CloudInitUserData {
        hostname: cfg.hostname.clone(),
        manage_etc_hosts: true,
        timezone: cfg.timezone.clone(),
        enable_ssh: true,
        ssh_pwauth: true,
        users: vec![user],
        write_files,
        bootcmd: vec!["rfkill unblock wifi".to_string()],
        runcmd: vec![
            format!("raspi-config nonint do_wifi_country {}", country),
            "rfkill unblock wifi".to_string(),
            "nmcli radio wifi on".to_string(),
            "nmcli connection reload".to_string(),
            "nmcli device wifi rescan || true".to_string(),
            "systemctl enable --now avahi-daemon".to_string(),
            "systemctl enable --now ssh".to_string(),
        ],
    };

    let body = serde_yaml::to_string(&doc)?;
    Ok(format!("#cloud-config\n{}", body))
}

/// Safely ensure `cfg80211.ieee80211_regdom=<CC>` is set on the single-line `cmdline.txt`.
pub fn patch_cmdline(existing: &str, wifi_country: &str) -> String {
    let cc = wifi_country.to_uppercase();
    let tokens: Vec<&str> = existing
        .split_whitespace()
        .filter(|t| !t.starts_with("cfg80211.ieee80211_regdom="))
        .collect();
    let mut line = tokens.join(" ");
    if !line.is_empty() {
        line.push(' ');
    }
    line.push_str(&format!("cfg80211.ieee80211_regdom={}\n", cc));
    line
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn hashes_password_in_sha512_crypt_format() {
        let h = hash_password_sha512("testpass123").expect("hash");
        assert!(h.starts_with("$6$"), "expected $6$ hash, got {}", h);
    }

    #[test]
    fn renders_valid_yaml_configs() {
        let cfg = PiConfig {
            username: "rodentcam".into(),
            password: "secret".into(),
            hostname: "rpbpi4".into(),
            wifi_country: "lk".into(),
            timezone: "Asia/Colombo".into(),
            include_ssh_key: true,
            ssh_pubkey: Some("ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAItest user@host".into()),
            wifi_networks: vec![
                WifiNetwork {
                    ssid: "Think Tank Technologies".into(),
                    password: "pass:with#special".into(),
                },
                WifiNetwork {
                    ssid: "TSS_s20_plus".into(),
                    password: "12345678".into(),
                },
            ],
        };

        let net_yaml = render_network_config(&cfg).expect("network-config");
        let parsed_net: serde_yaml::Value = serde_yaml::from_str(&net_yaml).expect("valid yaml");
        assert_eq!(parsed_net["network"]["version"], 2);
        assert_eq!(parsed_net["network"]["wifis"]["wlan0"]["regulatory-domain"], "LK");

        let hash = hash_password_sha512(&cfg.password).unwrap();
        let ud_yaml = render_user_data(&cfg, &hash).expect("user-data");
        assert!(ud_yaml.starts_with("#cloud-config\n"));
        let parsed_ud: serde_yaml::Value = serde_yaml::from_str(&ud_yaml).expect("valid yaml");
        assert_eq!(parsed_ud["hostname"], "rpbpi4");
        assert_eq!(parsed_ud["enable_ssh"], true);
        let wf = parsed_ud["write_files"].as_sequence().expect("write_files list");
        assert_eq!(wf.len(), 2);
        assert_eq!(wf[0]["permissions"], "0600");
        assert!(wf[0]["content"].as_str().unwrap().contains("ssid=Think Tank Technologies"));
        assert!(wf[1]["content"].as_str().unwrap().contains("ssid=TSS_s20_plus"));
        let runcmd = parsed_ud["runcmd"].as_sequence().expect("runcmd list");
        assert!(runcmd.iter().all(|v| v.is_string()));
        assert!(runcmd.iter().any(|v| v.as_str() == Some("nmcli radio wifi on")));
        assert!(runcmd.iter().any(|v| v.as_str() == Some("nmcli connection reload")));
    }

    #[test]
    fn patches_cmdline_single_line() {
        let orig = "console=serial0,115200 root=PARTUUID=abc-02 rootwait resize\n";
        let out = patch_cmdline(orig, "lk");
        assert_eq!(out.lines().count(), 1);
        assert!(out.ends_with("cfg80211.ieee80211_regdom=LK\n"));
    }
}
