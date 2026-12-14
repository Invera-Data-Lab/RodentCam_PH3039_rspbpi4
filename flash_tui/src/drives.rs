use anyhow::Result;

#[derive(Debug, Clone)]
pub struct DriveInfo {
    /// Device path to open for raw flashing (e.g. `/dev/sda`, `/dev/rdisk2`, `\\.\PhysicalDrive1`)
    pub device_path: String,
    /// Base OS disk identifier for unmount/eject (e.g. `/dev/sda`, `/dev/disk2`, `1`)
    pub os_disk_id: String,
    pub model: String,
    pub size_bytes: u64,
    pub bus_info: String,
    pub mount_points: Vec<String>,
}

/// Returns true if the current process has root / Administrator privileges.
pub fn is_elevated() -> bool {
    #[cfg(unix)]
    {
        unsafe { libc::geteuid() == 0 }
    }
    #[cfg(windows)]
    {
        std::process::Command::new("net")
            .args(["session"])
            .output()
            .map(|o| o.status.success())
            .unwrap_or(false)
    }
    #[cfg(not(any(unix, windows)))]
    {
        false
    }
}

/// Cross-platform discovery of removable USB / SD card block devices.
/// Strictly excludes internal/system boot disks.
pub fn list_removable_drives() -> Result<Vec<DriveInfo>> {
    #[cfg(target_os = "linux")]
    {
        list_drives_linux()
    }
    #[cfg(target_os = "macos")]
    {
        list_drives_macos()
    }
    #[cfg(windows)]
    {
        list_drives_windows()
    }
    #[cfg(not(any(target_os = "linux", target_os = "macos", windows)))]
    {
        Ok(Vec::new())
    }
}

/// Unmount any mounted partitions on the target drive prior to raw flashing.
pub fn unmount_drive(drive: &DriveInfo) -> Result<()> {
    #[cfg(target_os = "linux")]
    {
        unmount_linux(drive)
    }
    #[cfg(target_os = "macos")]
    {
        unmount_macos(drive)
    }
    #[cfg(windows)]
    {
        unmount_windows(drive)
    }
    #[cfg(not(any(target_os = "linux", target_os = "macos", windows)))]
    {
        let _ = drive;
        Ok(())
    }
}

/// Flush OS buffers and notify the OS / safely eject after flashing completes.
pub fn post_flash_sync_and_eject(drive: &DriveInfo) {
    #[cfg(target_os = "linux")]
    {
        let _ = std::process::Command::new("sync").status();
        let _ = std::process::Command::new("blockdev")
            .args(["--flushbufs", &drive.device_path])
            .status();
        let _ = std::process::Command::new("partprobe")
            .arg(&drive.device_path)
            .status();
    }
    #[cfg(target_os = "macos")]
    {
        let _ = std::process::Command::new("diskutil")
            .args(["eject", &drive.os_disk_id])
            .status();
    }
    #[cfg(windows)]
    {
        let ps = format!("Update-Disk -Number {}", drive.os_disk_id);
        let _ = std::process::Command::new("powershell")
            .args(["-NoProfile", "-Command", &ps])
            .status();
    }
    #[cfg(not(any(target_os = "linux", target_os = "macos", windows)))]
    {
        let _ = drive;
    }
}

#[cfg(target_os = "linux")]
fn list_drives_linux() -> Result<Vec<DriveInfo>> {
    use std::collections::HashMap;
    use std::fs;
    use std::path::Path;

    // Parse /proc/mounts to collect mountpoints per block device and detect system disks
    let mut mounts_by_dev: HashMap<String, Vec<String>> = HashMap::new();
    if let Ok(mounts) = fs::read_to_string("/proc/mounts") {
        for line in mounts.lines() {
            let parts: Vec<&str> = line.split_whitespace().collect();
            if parts.len() >= 2 && parts[0].starts_with("/dev/") {
                mounts_by_dev
                    .entry(parts[0].to_string())
                    .or_default()
                    .push(parts[1].to_string());
            }
        }
    }

    let mut drives = Vec::new();
    let sys_block = Path::new("/sys/block");
    if !sys_block.exists() {
        return Ok(drives);
    }

    for entry in fs::read_dir(sys_block)? {
        let entry = entry?;
        let name = entry.file_name().to_string_lossy().to_string();
        if !(name.starts_with("sd") || name.starts_with("mmcblk")) {
            continue;
        }

        let dev_dir = entry.path();
        let size_sectors: u64 = fs::read_to_string(dev_dir.join("size"))
            .ok()
            .and_then(|s| s.trim().parse().ok())
            .unwrap_or(0);
        if size_sectors == 0 {
            continue;
        }

        let removable = fs::read_to_string(dev_dir.join("removable"))
            .ok()
            .map(|s| s.trim() == "1")
            .unwrap_or(false);

        let real_path = fs::canonicalize(&dev_dir).unwrap_or_else(|_| dev_dir.clone());
        let usb_info = find_linux_usb_info(&real_path);
        let is_usb = usb_info.is_some();

        // Only expose removable or USB devices (never internal SATA/NVMe system drives)
        if !removable && !is_usb {
            continue;
        }

        let dev_path = format!("/dev/{}", name);
        let mut mount_points = Vec::new();
        let mut has_critical_mount = false;
        for (mdev, mpts) in &mounts_by_dev {
            if mdev == &dev_path || mdev.starts_with(&dev_path) {
                for mp in mpts {
                    if mp == "/" || mp == "/boot" || mp == "/boot/efi" || mp == "/home" {
                        has_critical_mount = true;
                    }
                    mount_points.push(mp.clone());
                }
            }
        }
        if has_critical_mount {
            continue;
        }

        let vendor = fs::read_to_string(dev_dir.join("device/vendor"))
            .unwrap_or_default()
            .trim()
            .to_string();
        let model_raw = fs::read_to_string(dev_dir.join("device/model"))
            .unwrap_or_default()
            .trim()
            .to_string();
        let model = format!("{} {}", vendor, model_raw).trim().to_string();
        let model = if model.is_empty() {
            "Removable Storage".to_string()
        } else {
            model
        };

        let bus_info = usb_info.unwrap_or_else(|| {
            if name.starts_with("mmcblk") {
                "SD/MMC Slot".to_string()
            } else {
                "Removable".to_string()
            }
        });

        drives.push(DriveInfo {
            device_path: dev_path.clone(),
            os_disk_id: dev_path,
            model,
            size_bytes: size_sectors * 512,
            bus_info,
            mount_points,
        });
    }

    drives.sort_by(|a, b| a.device_path.cmp(&b.device_path));
    Ok(drives)
}

#[cfg(target_os = "linux")]
fn find_linux_usb_info(start: &std::path::Path) -> Option<String> {
    use std::fs;
    let mut cur = Some(start);
    while let Some(dir) = cur {
        let vid_p = dir.join("idVendor");
        let pid_p = dir.join("idProduct");
        if vid_p.exists() && pid_p.exists() {
            let vid = fs::read_to_string(vid_p).ok()?.trim().to_string();
            let pid = fs::read_to_string(pid_p).ok()?.trim().to_string();
            let bus = fs::read_to_string(dir.join("busnum"))
                .ok()
                .map(|s| s.trim().to_string())
                .unwrap_or_else(|| "?".to_string());
            let dev = fs::read_to_string(dir.join("devnum"))
                .ok()
                .map(|s| s.trim().to_string())
                .unwrap_or_else(|| "?".to_string());
            return Some(format!("USB Bus {} Dev {} ({}:{})", bus, dev, vid, pid));
        }
        cur = dir.parent();
    }
    None
}

#[cfg(target_os = "linux")]
fn unmount_linux(drive: &DriveInfo) -> Result<()> {
    use std::fs;
    if let Ok(mounts) = fs::read_to_string("/proc/mounts") {
        let mut to_unmount = Vec::new();
        for line in mounts.lines() {
            let parts: Vec<&str> = line.split_whitespace().collect();
            if parts.len() >= 2
                && (parts[0] == drive.device_path || parts[0].starts_with(&drive.device_path))
            {
                to_unmount.push(parts[0].to_string());
            }
        }
        for dev in to_unmount {
            let status = std::process::Command::new("umount").arg(&dev).status();
            if !matches!(status, Ok(s) if s.success()) {
                let _ = std::process::Command::new("umount")
                    .args(["-l", &dev])
                    .status();
            }
        }
    }
    Ok(())
}

#[cfg(target_os = "macos")]
fn list_drives_macos() -> Result<Vec<DriveInfo>> {
    use std::process::Command;

    let out = Command::new("diskutil")
        .args(["list", "external", "physical"])
        .output()?;
    let text = String::from_utf8_lossy(&out.stdout);

    let mut disk_ids = Vec::new();
    for line in text.lines() {
        if line.starts_with("/dev/disk") {
            if let Some(dev) = line.split_whitespace().next() {
                disk_ids.push(dev.to_string());
            }
        }
    }

    let mut drives = Vec::new();
    for disk in disk_ids {
        let info_out = Command::new("diskutil").args(["info", &disk]).output()?;
        let info = String::from_utf8_lossy(&info_out.stdout);
        let mut model = "External Disk".to_string();
        let mut size_bytes = 0u64;
        let mut protocol = "USB/External".to_string();

        for line in info.lines() {
            if let Some((k, v)) = line.split_once(':') {
                let k = k.trim();
                let v = v.trim();
                if k == "Device / Media Name" && !v.is_empty() {
                    model = v.to_string();
                } else if k == "Protocol" && !v.is_empty() {
                    protocol = format!("{} External", v);
                } else if k == "Disk Size" {
                    // Format: "128.0 GB (128043712512 Bytes) (exactly ...)"
                    if let Some(start) = v.find('(') {
                        if let Some(end) = v[start + 1..].find(" Bytes") {
                            if let Ok(b) = v[start + 1..start + 1 + end].trim().parse::<u64>() {
                                size_bytes = b;
                            }
                        }
                    }
                }
            }
        }

        let raw_dev = disk.replacen("/dev/disk", "/dev/rdisk", 1);
        drives.push(DriveInfo {
            device_path: raw_dev,
            os_disk_id: disk,
            model,
            size_bytes,
            bus_info: protocol,
            mount_points: Vec::new(),
        });
    }

    Ok(drives)
}

#[cfg(target_os = "macos")]
fn unmount_macos(drive: &DriveInfo) -> Result<()> {
    let status = std::process::Command::new("diskutil")
        .args(["unmountDisk", "force", &drive.os_disk_id])
        .status()?;
    if !status.success() {
        anyhow::bail!("diskutil unmountDisk failed for {}", drive.os_disk_id);
    }
    Ok(())
}

#[cfg(windows)]
fn list_drives_windows() -> Result<Vec<DriveInfo>> {
    use std::process::Command;

    let ps = "Get-Disk | Where-Object { ($_.BusType -eq 'USB' -or $_.BusType -eq 'SD') -and -not $_.IsBoot -and -not $_.IsSystem } | ForEach-Object { \"$($_.Number)|$($_.FriendlyName)|$($_.Size)|$($_.BusType)\" }";
    let out = Command::new("powershell")
        .args(["-NoProfile", "-Command", ps])
        .output()?;
    let text = String::from_utf8_lossy(&out.stdout);

    let mut drives = Vec::new();
    for line in text.lines() {
        let parts: Vec<&str> = line.trim().split('|').collect();
        if parts.len() >= 4 {
            let num = parts[0].trim();
            let model = parts[1].trim();
            let size = parts[2].trim().parse::<u64>().unwrap_or(0);
            let bus = parts[3].trim();
            if !num.is_empty() && size > 0 {
                drives.push(DriveInfo {
                    device_path: format!(r"\\.\PhysicalDrive{}", num),
                    os_disk_id: num.to_string(),
                    model: if model.is_empty() {
                        "Removable Drive".to_string()
                    } else {
                        model.to_string()
                    },
                    size_bytes: size,
                    bus_info: format!("{} Removable", bus),
                    mount_points: Vec::new(),
                });
            }
        }
    }
    Ok(drives)
}

#[cfg(windows)]
fn unmount_windows(drive: &DriveInfo) -> Result<()> {
    // Clear existing partitions/drive letters so Windows allows direct raw writes to PhysicalDriveN
    let ps = format!(
        "Get-Disk -Number {} | Get-Partition -ErrorAction SilentlyContinue | Remove-Partition -Confirm:$false -ErrorAction SilentlyContinue; Update-Disk -Number {}",
        drive.os_disk_id, drive.os_disk_id
    );
    let _ = std::process::Command::new("powershell")
        .args(["-NoProfile", "-Command", &ps])
        .status();
    Ok(())
}
