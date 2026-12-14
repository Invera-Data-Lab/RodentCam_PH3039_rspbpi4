use anyhow::{Context, Result};
use flate2::read::GzDecoder;
use std::fs::{self, File};
use std::io::{Read};
use std::path::{Path, PathBuf};
use xz2::read::XzDecoder;

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum ImageFormat {
    RawImg,
    XzImg,
    GzImg,
    UnsupportedArchive,
}

impl ImageFormat {
    pub fn label(&self) -> &'static str {
        match self {
            Self::RawImg => "RAW .img",
            Self::XzImg => "XZ .img.xz",
            Self::GzImg => "GZIP .img.gz",
            Self::UnsupportedArchive => "Archive (not raw disk image)",
        }
    }
}

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum Compatibility {
    Compatible,
    CompatibleWithWarning,
    Incompatible,
}

#[derive(Debug, Clone)]
pub struct MbrSummary {
    pub boot_part_start_lba: u64,
    pub boot_part_sectors: u64,
    pub boot_part_type: u8,
    pub root_part_sectors: u64,
    pub root_part_type: u8,
    pub estimated_uncompressed_bytes: u64,
}

#[derive(Debug, Clone)]
pub struct ImageEntry {
    pub path: PathBuf,
    pub file_name: String,
    pub compressed_bytes: u64,
    pub estimated_uncompressed_bytes: Option<u64>,
    pub format: ImageFormat,
    pub compatibility: Compatibility,
    pub detected_os: String,
    pub detail: String,
}

/// Automatically locate the `images/` directory relative to cwd or executable.
pub fn find_images_dir(override_dir: Option<PathBuf>) -> PathBuf {
    if let Some(dir) = override_dir {
        return dir;
    }

    let mut candidates = Vec::new();
    if let Ok(cwd) = std::env::current_dir() {
        candidates.push(cwd.join("images"));
        if let Some(parent) = cwd.parent() {
            candidates.push(parent.join("images"));
        }
    }
    if let Ok(exe) = std::env::current_exe() {
        if let Some(exe_dir) = exe.parent() {
            candidates.push(exe_dir.join("images"));
            if let Some(p1) = exe_dir.parent() {
                candidates.push(p1.join("images"));
                if let Some(p2) = p1.parent() {
                    candidates.push(p2.join("images"));
                    if let Some(p3) = p2.parent() {
                        candidates.push(p3.join("images"));
                    }
                }
            }
        }
    }

    for cand in &candidates {
        if cand.is_dir() {
            return cand.clone();
        }
    }

    std::env::current_dir()
        .unwrap_or_else(|_| PathBuf::from("."))
        .join("images")
}

/// Scan the images directory and inspect every candidate file for Raspberry Pi OS compatibility.
pub fn scan_images(dir: &Path) -> Result<Vec<ImageEntry>> {
    if !dir.exists() {
        return Ok(Vec::new());
    }

    let mut entries = Vec::new();
    for item in fs::read_dir(dir).with_context(|| format!("Failed to read {}", dir.display()))? {
        let item = item?;
        let path = item.path();
        if !path.is_file() {
            continue;
        }
        let name = item.file_name().to_string_lossy().to_string();
        if name.starts_with('.') {
            continue;
        }
        entries.push(inspect_image(&path));
    }

    // Sort compatible Raspberry Pi OS images first, then alphabetically
    entries.sort_by(|a, b| {
        let rank = |c: Compatibility| match c {
            Compatibility::Compatible => 0,
            Compatibility::CompatibleWithWarning => 1,
            Compatibility::Incompatible => 2,
        };
        rank(a.compatibility)
            .cmp(&rank(b.compatibility))
            .then_with(|| a.file_name.cmp(&b.file_name))
    });

    Ok(entries)
}

pub fn inspect_image(path: &Path) -> ImageEntry {
    let file_name = path
        .file_name()
        .map(|s| s.to_string_lossy().to_string())
        .unwrap_or_else(|| path.display().to_string());
    let lower = file_name.to_lowercase();
    let compressed_bytes = fs::metadata(path).map(|m| m.len()).unwrap_or(0);

    let format = if lower.ends_with(".img.xz") {
        ImageFormat::XzImg
    } else if lower.ends_with(".img.gz") {
        ImageFormat::GzImg
    } else if lower.ends_with(".img") {
        ImageFormat::RawImg
    } else {
        ImageFormat::UnsupportedArchive
    };

    if format == ImageFormat::UnsupportedArchive {
        let detail = if lower.ends_with(".tar.gz") || lower.ends_with(".tgz") || lower.ends_with(".tar.xz") {
            "Rootfs tarball archive — cannot be raw-flashed to an SD card (needs a .img / .img.xz Raspberry Pi OS image).".to_string()
        } else {
            "Unsupported file type — expected a Raspberry Pi OS .img, .img.xz, or .img.gz disk image.".to_string()
        };
        return ImageEntry {
            path: path.to_path_buf(),
            file_name,
            compressed_bytes,
            estimated_uncompressed_bytes: None,
            format,
            compatibility: Compatibility::Incompatible,
            detected_os: "Not a raw Raspberry Pi OS image".to_string(),
            detail,
        };
    }

    match read_mbr_summary(path, format, compressed_bytes) {
        Ok(Some(mbr)) => {
            let is_fat_boot = matches!(mbr.boot_part_type, 0x0B | 0x0C | 0x0E);
            let is_linux_root = mbr.root_part_type == 0x83;
            let boot_mib = (mbr.boot_part_sectors * 512) / (1024 * 1024);
            let root_mib = (mbr.root_part_sectors * 512) / (1024 * 1024);

            if !is_fat_boot || !is_linux_root {
                return ImageEntry {
                    path: path.to_path_buf(),
                    file_name,
                    compressed_bytes,
                    estimated_uncompressed_bytes: Some(mbr.estimated_uncompressed_bytes),
                    format,
                    compatibility: Compatibility::Incompatible,
                    detected_os: "Unknown disk image".to_string(),
                    detail: format!(
                        "MBR layout mismatch (p1=0x{:02X}, p2=0x{:02X}). Raspberry Pi OS requires FAT32 bootfs + Linux ext4 rootfs.",
                        mbr.boot_part_type, mbr.root_part_type
                    ),
                };
            }

            let is_raspios_name = lower.contains("raspios") || lower.contains("raspbian");
            let release = if lower.contains("trixie") {
                "Trixie (Debian 13)"
            } else if lower.contains("bookworm") {
                "Bookworm (Debian 12)"
            } else if lower.contains("bullseye") {
                "Bullseye (Debian 11)"
            } else {
                "Unknown release"
            };
            let arch = if lower.contains("arm64") {
                "arm64 (64-bit)"
            } else if lower.contains("armhf") {
                "armhf (32-bit)"
            } else {
                "ARM"
            };
            let edition = if lower.contains("lite") {
                "Lite"
            } else if lower.contains("full") {
                "Full"
            } else {
                "Desktop"
            };

            if is_raspios_name {
                ImageEntry {
                    path: path.to_path_buf(),
                    file_name,
                    compressed_bytes,
                    estimated_uncompressed_bytes: Some(mbr.estimated_uncompressed_bytes),
                    format,
                    compatibility: Compatibility::Compatible,
                    detected_os: format!("Raspberry Pi OS {} {} {}", release, arch, edition),
                    detail: format!(
                        "Pi 4 compatible • MBR OK: FAT32 bootfs ({} MiB) + Linux rootfs ({} MiB)",
                        boot_mib, root_mib
                    ),
                }
            } else {
                ImageEntry {
                    path: path.to_path_buf(),
                    file_name,
                    compressed_bytes,
                    estimated_uncompressed_bytes: Some(mbr.estimated_uncompressed_bytes),
                    format,
                    compatibility: Compatibility::CompatibleWithWarning,
                    detected_os: format!("Generic Pi-layout image ({})", arch),
                    detail: format!(
                        "Valid FAT32 ({} MiB) + Linux ({} MiB) MBR, but filename does not indicate official Raspberry Pi OS. cloud-init config may vary.",
                        boot_mib, root_mib
                    ),
                }
            }
        }
        Ok(None) => ImageEntry {
            path: path.to_path_buf(),
            file_name,
            compressed_bytes,
            estimated_uncompressed_bytes: None,
            format,
            compatibility: Compatibility::Incompatible,
            detected_os: "Invalid disk image".to_string(),
            detail: "Missing MBR boot signature (0x55AA). Image may be truncated or corrupted."
                .to_string(),
        },
        Err(e) => ImageEntry {
            path: path.to_path_buf(),
            file_name,
            compressed_bytes,
            estimated_uncompressed_bytes: None,
            format,
            compatibility: Compatibility::Incompatible,
            detected_os: "Unreadable image".to_string(),
            detail: format!("Failed to inspect image header: {}", e),
        },
    }
}

pub fn parse_mbr_bytes(mbr: &[u8; 512], fallback_size: u64) -> Option<MbrSummary> {
    if mbr[510] != 0x55 || mbr[511] != 0xAA {
        return None;
    }

    let parse_part = |idx: usize| -> (u8, u64, u64) {
        let base = 446 + idx * 16;
        let ptype = mbr[base + 4];
        let start = u32::from_le_bytes([
            mbr[base + 8],
            mbr[base + 9],
            mbr[base + 10],
            mbr[base + 11],
        ]) as u64;
        let sectors = u32::from_le_bytes([
            mbr[base + 12],
            mbr[base + 13],
            mbr[base + 14],
            mbr[base + 15],
        ]) as u64;
        (ptype, start, sectors)
    };

    let (p1_type, p1_start, p1_sectors) = parse_part(0);
    let (p2_type, p2_start, p2_sectors) = parse_part(1);

    let max_end_sector = (p1_start + p1_sectors).max(p2_start + p2_sectors);
    let est_bytes = if max_end_sector > 0 {
        max_end_sector * 512
    } else {
        fallback_size
    };

    Some(MbrSummary {
        boot_part_start_lba: p1_start,
        boot_part_sectors: p1_sectors,
        boot_part_type: p1_type,
        root_part_sectors: p2_sectors,
        root_part_type: p2_type,
        estimated_uncompressed_bytes: est_bytes,
    })
}

fn read_mbr_summary(
    path: &Path,
    format: ImageFormat,
    compressed_bytes: u64,
) -> Result<Option<MbrSummary>> {
    let file = File::open(path)?;
    let mut header = [0u8; 512];

    match format {
        ImageFormat::RawImg => {
            let mut f = file;
            f.read_exact(&mut header)?;
        }
        ImageFormat::XzImg => {
            let mut dec = XzDecoder::new(file);
            dec.read_exact(&mut header)?;
        }
        ImageFormat::GzImg => {
            let mut dec = GzDecoder::new(file);
            dec.read_exact(&mut header)?;
        }
        ImageFormat::UnsupportedArchive => return Ok(None),
    }

    let fallback = if format == ImageFormat::RawImg {
        compressed_bytes
    } else {
        compressed_bytes.saturating_mul(5)
    };

    Ok(parse_mbr_bytes(&header, fallback))
}

pub fn format_bytes(bytes: u64) -> String {
    const KIB: f64 = 1024.0;
    const MIB: f64 = KIB * 1024.0;
    const GIB: f64 = MIB * 1024.0;
    let b = bytes as f64;
    if b >= GIB {
        format!("{:.2} GiB", b / GIB)
    } else if b >= MIB {
        format!("{:.1} MiB", b / MIB)
    } else if b >= KIB {
        format!("{:.1} KiB", b / KIB)
    } else {
        format!("{} B", bytes)
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn detects_valid_pi_mbr() {
        let mut mbr = [0u8; 512];
        mbr[510] = 0x55;
        mbr[511] = 0xAA;
        // Partition 1: FAT32 LBA (0x0C), start 16384, size 1048576 (512 MiB)
        mbr[446 + 4] = 0x0C;
        mbr[446 + 8..446 + 12].copy_from_slice(&16384u32.to_le_bytes());
        mbr[446 + 12..446 + 16].copy_from_slice(&1048576u32.to_le_bytes());
        // Partition 2: Linux (0x83), start 1064960, size 5029888
        mbr[462 + 4] = 0x83;
        mbr[462 + 8..462 + 12].copy_from_slice(&1064960u32.to_le_bytes());
        mbr[462 + 12..462 + 16].copy_from_slice(&5029888u32.to_le_bytes());

        let parsed = parse_mbr_bytes(&mbr, 0).expect("valid MBR");
        assert_eq!(parsed.boot_part_type, 0x0C);
        assert_eq!(parsed.root_part_type, 0x83);
        assert_eq!(parsed.boot_part_start_lba, 16384);
        assert_eq!(parsed.estimated_uncompressed_bytes, (1064960 + 5029888) * 512);
    }
}
