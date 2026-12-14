use anyhow::Result;

#[derive(Debug, Clone, PartialEq, Eq)]
pub struct WifiNetwork {
    pub ssid: String,
    pub password: String,
}

/// Attempt to import saved Wi-Fi networks (SSID + PSK) from the host OS.
/// Works on Linux (NetworkManager `nmcli`) and Windows (`netsh wlan`).
pub fn import_saved_wifi_networks() -> Result<(Vec<WifiNetwork>, String)> {
    #[cfg(target_os = "linux")]
    {
        import_linux_nmcli()
    }
    #[cfg(windows)]
    {
        import_windows_netsh()
    }
    #[cfg(target_os = "macos")]
    {
        Ok((
            Vec::new(),
            "macOS Keychain blocks bulk Wi-Fi export. Press 'a' to add Wi-Fi networks manually."
                .to_string(),
        ))
    }
    #[cfg(not(any(target_os = "linux", target_os = "macos", windows)))]
    {
        Ok((
            Vec::new(),
            "Auto-import not supported on this OS. Press 'a' to add networks manually.".to_string(),
        ))
    }
}

#[cfg(target_os = "linux")]
fn import_linux_nmcli() -> Result<(Vec<WifiNetwork>, String)> {
    use std::process::Command;

    let list_out = Command::new("nmcli")
        .args(["-t", "-f", "NAME,TYPE", "connection", "show"])
        .output();

    let list_out = match list_out {
        Ok(o) if o.status.success() => o,
        _ => {
            return Ok((
                Vec::new(),
                "NetworkManager (nmcli) unavailable. Add Wi-Fi networks manually with 'a'."
                    .to_string(),
            ));
        }
    };

    let mut found = Vec::new();
    let mut seen_ssids = std::collections::HashSet::new();

    for line in String::from_utf8_lossy(&list_out.stdout).lines() {
        let Some((name, ctype)) = line.rsplit_once(':') else {
            continue;
        };
        if ctype != "802-11-wireless" {
            continue;
        }
        let ssid_out = Command::new("nmcli")
            .args(["-g", "802-11-wireless.ssid", "connection", "show", name])
            .output();
        let Ok(ssid_out) = ssid_out else { continue };
        let ssid = String::from_utf8_lossy(&ssid_out.stdout).trim().to_string();
        if ssid.is_empty() || !seen_ssids.insert(ssid.clone()) {
            continue;
        }

        let psk_out = Command::new("nmcli")
            .args([
                "-s",
                "-g",
                "802-11-wireless-security.psk",
                "connection",
                "show",
                name,
            ])
            .output();
        let password = match psk_out {
            Ok(o) if o.status.success() => String::from_utf8_lossy(&o.stdout).trim().to_string(),
            _ => String::new(),
        };

        found.push(WifiNetwork { ssid, password });
    }

    let msg = format!(
        "Loaded {} saved Wi-Fi profile(s) from NetworkManager (remove any you don't want with 'd').",
        found.len()
    );
    Ok((found, msg))
}

#[cfg(windows)]
fn import_windows_netsh() -> Result<(Vec<WifiNetwork>, String)> {
    use std::process::Command;

    let out = Command::new("netsh")
        .args(["wlan", "show", "profiles"])
        .output();
    let out = match out {
        Ok(o) if o.status.success() => o,
        _ => {
            return Ok((
                Vec::new(),
                "Could not query Windows WLAN profiles. Add Wi-Fi networks manually with 'a'."
                    .to_string(),
            ));
        }
    };

    let mut profiles = Vec::new();
    for line in String::from_utf8_lossy(&out.stdout).lines() {
        if let Some((_, rhs)) = line.split_once("All User Profile") {
            if let Some((_, name)) = rhs.split_once(':') {
                let name = name.trim();
                if !name.is_empty() {
                    profiles.push(name.to_string());
                }
            }
        }
    }

    let mut found = Vec::new();
    for ssid in profiles {
        let detail = Command::new("netsh")
            .args(["wlan", "show", "profile", &format!("name={}", ssid), "key=clear"])
            .output();
        let mut password = String::new();
        if let Ok(o) = detail {
            for line in String::from_utf8_lossy(&o.stdout).lines() {
                if let Some((_, rhs)) = line.split_once("Key Content") {
                    if let Some((_, val)) = rhs.split_once(':') {
                        password = val.trim().to_string();
                        break;
                    }
                }
            }
        }
        found.push(WifiNetwork { ssid, password });
    }

    let msg = format!(
        "Loaded {} saved Wi-Fi profile(s) from Windows WLAN.",
        found.len()
    );
    Ok((found, msg))
}
