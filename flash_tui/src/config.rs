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

/// Detect an existing SSH public key on Linux, macOS, or Windows (`~/.ssh/id_ed25519.pub` or `id_rsa.pub`).
pub fn detect_local_ssh_pubkey() -> Option<(PathBuf, String)> {
    let home = dirs::home_dir()?;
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
pub fn render_network_config(cfg: &PiConfig) -> Result<String> {
    let mut ethernets = BTreeMap::new();
    ethernets.insert(
        "eth0".to_string(),
        NetplanEth {
            dhcp4: true,
            optional: true,
        },
    );

    let wifis = if cfg.wifi_networks.is_empty() {
        None
    } else {
        let mut aps = BTreeMap::new();
        for net in &cfg.wifi_networks {
            let pw = if net.password.is_empty() {
                None
            } else {
                Some(net.password.clone())
            };
            aps.insert(net.ssid.clone(), NetplanAp { password: pw });
        }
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
        Some(map)
    };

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
    bootcmd: Vec<Vec<String>>,
    runcmd: Vec<Vec<String>>,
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

    let doc = CloudInitUserData {
        hostname: cfg.hostname.clone(),
        manage_etc_hosts: true,
        timezone: cfg.timezone.clone(),
        enable_ssh: true,
        ssh_pwauth: true,
        users: vec![user],
        bootcmd: vec![vec!["rfkill".into(), "unblock".into(), "wifi".into()]],
        runcmd: vec![
            vec![
                "raspi-config".into(),
                "nonint".into(),
                "do_wifi_country".into(),
                country,
            ],
            vec!["rfkill".into(), "unblock".into(), "wifi".into()],
            vec!["nmcli".into(), "radio".into(), "wifi".into(), "on".into()],
            vec![
                "sh".into(),
                "-c".into(),
                "nmcli device wifi rescan || true".into(),
            ],
            vec![
                "systemctl".into(),
                "enable".into(),
                "--now".into(),
                "avahi-daemon".into(),
            ],
            vec![
                "systemctl".into(),
                "enable".into(),
                "--now".into(),
                "ssh".into(),
            ],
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
    }

    #[test]
    fn patches_cmdline_single_line() {
        let orig = "console=serial0,115200 root=PARTUUID=abc-02 rootwait resize\n";
        let out = patch_cmdline(orig, "lk");
        assert_eq!(out.lines().count(), 1);
        assert!(out.ends_with("cfg80211.ieee80211_regdom=LK\n"));
    }
}
