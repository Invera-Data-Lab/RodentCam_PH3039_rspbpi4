use crate::config::{
    hash_password_sha512, patch_cmdline, render_network_config, render_user_data, PiConfig,
};
use crate::drives::{post_flash_sync_and_eject, unmount_drive, DriveInfo};
use crate::image::{parse_mbr_bytes, ImageEntry, ImageFormat};
use anyhow::{anyhow, Context, Result};
use fatfs::{FileSystem, FsOptions};
use flate2::read::GzDecoder;
use std::alloc::{alloc_zeroed, dealloc, Layout};
use std::fs::{File, OpenOptions};
use std::io::{self, Read, Seek, SeekFrom, Write};
use std::path::Path;
use std::sync::mpsc::Sender;
use std::time::Instant;
use xz2::read::XzDecoder;

const CHUNK_SIZE: usize = 1024 * 1024; // 1 MiB aligned chunks (prevents USB SD reader disconnects)
const ALIGNMENT: usize = 4096;
const SECTOR_SIZE: usize = 512;

#[derive(Debug, Clone)]
pub enum FlashEvent {
    Log(String),
    Progress {
        bytes_written: u64,
        total_bytes: u64,
        mb_per_sec: f64,
    },
    Stage(String),
    Finished,
    Failed(String),
}

struct AlignedBuffer {
    ptr: *mut u8,
    layout: Layout,
}

impl AlignedBuffer {
    fn new(size: usize, align: usize) -> Result<Self> {
        let layout = Layout::from_size_align(size, align)
            .map_err(|e| anyhow!("Invalid buffer layout: {}", e))?;
        let ptr = unsafe { alloc_zeroed(layout) };
        if ptr.is_null() {
            return Err(anyhow!("Failed to allocate aligned flash buffer"));
        }
        Ok(Self { ptr, layout })
    }

    fn as_mut_slice(&mut self) -> &mut [u8] {
        unsafe { std::slice::from_raw_parts_mut(self.ptr, self.layout.size()) }
    }
}

impl Drop for AlignedBuffer {
    fn drop(&mut self) {
        unsafe {
            dealloc(self.ptr, self.layout);
        }
    }
}

/// Sector-aligned Read + Write + Seek wrapper over a single MBR partition inside a raw disk or image.
/// Guarantees every underlying OS read/write is 512-byte aligned, which works identically on
/// Linux (`/dev/sdX`), macOS (`/dev/diskN`), Windows (`\\.\PhysicalDriveN`), and regular files.
pub struct SectorAlignedPartition {
    inner: File,
    base_offset: u64,
    length: u64,
    pos: u64,
}

impl SectorAlignedPartition {
    pub fn new(inner: File, base_offset: u64, length: u64) -> Result<Self> {
        if base_offset % SECTOR_SIZE as u64 != 0 || length % SECTOR_SIZE as u64 != 0 {
            return Err(anyhow!("Partition offset and length must be 512-byte aligned"));
        }
        Ok(Self {
            inner,
            base_offset,
            length,
            pos: 0,
        })
    }

    fn read_sector(&mut self, abs_sector_offset: u64, out: &mut [u8; SECTOR_SIZE]) -> io::Result<()> {
        self.inner.seek(SeekFrom::Start(abs_sector_offset))?;
        self.inner.read_exact(out)
    }

    fn write_sector(&mut self, abs_sector_offset: u64, data: &[u8; SECTOR_SIZE]) -> io::Result<()> {
        self.inner.seek(SeekFrom::Start(abs_sector_offset))?;
        self.inner.write_all(data)
    }
}

impl Seek for SectorAlignedPartition {
    fn seek(&mut self, pos: SeekFrom) -> io::Result<u64> {
        let new_pos: i128 = match pos {
            SeekFrom::Start(v) => v as i128,
            SeekFrom::End(delta) => self.length as i128 + delta as i128,
            SeekFrom::Current(delta) => self.pos as i128 + delta as i128,
        };
        if new_pos < 0 || new_pos > self.length as i128 {
            return Err(io::Error::new(
                io::ErrorKind::InvalidInput,
                "Seek outside partition bounds",
            ));
        }
        self.pos = new_pos as u64;
        Ok(self.pos)
    }
}

impl Read for SectorAlignedPartition {
    fn read(&mut self, buf: &mut [u8]) -> io::Result<usize> {
        if self.pos >= self.length || buf.is_empty() {
            return Ok(0);
        }
        let max_len = ((self.length - self.pos) as usize).min(buf.len());
        let mut copied = 0usize;
        let mut sector_buf = [0u8; SECTOR_SIZE];

        while copied < max_len {
            let abs_pos = self.base_offset + self.pos;
            let sector_start = abs_pos - (abs_pos % SECTOR_SIZE as u64);
            let offset_in_sector = (abs_pos % SECTOR_SIZE as u64) as usize;
            let take = (SECTOR_SIZE - offset_in_sector).min(max_len - copied);

            self.read_sector(sector_start, &mut sector_buf)?;
            buf[copied..copied + take]
                .copy_from_slice(&sector_buf[offset_in_sector..offset_in_sector + take]);

            copied += take;
            self.pos += take as u64;
        }

        Ok(copied)
    }
}

impl Write for SectorAlignedPartition {
    fn write(&mut self, buf: &[u8]) -> io::Result<usize> {
        if self.pos >= self.length || buf.is_empty() {
            return Ok(0);
        }
        let max_len = ((self.length - self.pos) as usize).min(buf.len());
        let mut written = 0usize;
        let mut sector_buf = [0u8; SECTOR_SIZE];

        while written < max_len {
            let abs_pos = self.base_offset + self.pos;
            let sector_start = abs_pos - (abs_pos % SECTOR_SIZE as u64);
            let offset_in_sector = (abs_pos % SECTOR_SIZE as u64) as usize;
            let put = (SECTOR_SIZE - offset_in_sector).min(max_len - written);

            if offset_in_sector != 0 || put != SECTOR_SIZE {
                self.read_sector(sector_start, &mut sector_buf)?;
            }
            sector_buf[offset_in_sector..offset_in_sector + put]
                .copy_from_slice(&buf[written..written + put]);
            self.write_sector(sector_start, &sector_buf)?;

            written += put;
            self.pos += put as u64;
        }

        Ok(written)
    }

    fn flush(&mut self) -> io::Result<()> {
        self.inner.flush()?;
        self.inner.sync_all()
    }
}

fn open_raw_device_for_flash(path: &str) -> Result<(File, bool)> {
    #[cfg(target_os = "linux")]
    {
        use std::os::unix::fs::OpenOptionsExt;
        if let Ok(f) = OpenOptions::new()
            .write(true)
            .custom_flags(libc::O_DIRECT)
            .open(path)
        {
            return Ok((f, true));
        }
    }
    #[cfg(windows)]
    {
        use std::os::windows::fs::OpenOptionsExt;
        const FILE_FLAG_NO_BUFFERING: u32 = 0x2000_0000;
        const FILE_FLAG_WRITE_THROUGH: u32 = 0x8000_0000;
        if let Ok(f) = OpenOptions::new()
            .write(true)
            .custom_flags(FILE_FLAG_NO_BUFFERING | FILE_FLAG_WRITE_THROUGH)
            .open(path)
        {
            return Ok((f, true));
        }
    }
    let f = OpenOptions::new()
        .write(true)
        .open(path)
        .with_context(|| format!("Failed to open {} for writing (are you running as root/Administrator?)", path))?;
    Ok((f, false))
}

fn read_full_chunk<R: Read>(reader: &mut R, buf: &mut [u8]) -> io::Result<usize> {
    let mut filled = 0;
    while filled < buf.len() {
        match reader.read(&mut buf[filled..]) {
            Ok(0) => break,
            Ok(n) => filled += n,
            Err(e) if e.kind() == io::ErrorKind::Interrupted => continue,
            Err(e) => return Err(e),
        }
    }
    Ok(filled)
}

fn overwrite_fat_file<T: fatfs::ReadWriteSeek>(
    root: &fatfs::Dir<'_, T>,
    name: &str,
    content: &[u8],
) -> Result<()> {
    let mut file = root
        .create_file(name)
        .with_context(|| format!("Failed to create {} on bootfs", name))?;
    file.truncate()
        .with_context(|| format!("Failed to truncate {} on bootfs", name))?;
    file.write_all(content)
        .with_context(|| format!("Failed to write {} on bootfs", name))?;
    file.flush()
        .with_context(|| format!("Failed to flush {} on bootfs", name))?;
    Ok(())
}

/// Inject Raspberry Pi OS headless configuration directly into the FAT32 `bootfs` partition (MBR partition 1).
pub fn inject_headless_config(
    target_path: &Path,
    cfg: &PiConfig,
    pass_hash: &str,
    mut log: impl FnMut(String),
) -> Result<()> {
    let mut file = OpenOptions::new()
        .read(true)
        .write(true)
        .open(target_path)
        .with_context(|| format!("Failed to reopen {} for bootfs config", target_path.display()))?;

    let mut mbr = [0u8; 512];
    file.seek(SeekFrom::Start(0))?;
    file.read_exact(&mut mbr)?;

    let summary = parse_mbr_bytes(&mbr, 0)
        .ok_or_else(|| anyhow!("Flashed target does not contain a valid MBR signature (0x55AA)"))?;

    if !matches!(summary.boot_part_type, 0x0B | 0x0C | 0x0E) || summary.boot_part_sectors == 0 {
        return Err(anyhow!(
            "Partition 1 is not a valid FAT32 bootfs partition (type=0x{:02X})",
            summary.boot_part_type
        ));
    }

    let part_start = summary.boot_part_start_lba * SECTOR_SIZE as u64;
    let part_len = summary.boot_part_sectors * SECTOR_SIZE as u64;
    log(format!(
        "Opened FAT32 bootfs at LBA {} ({} MiB) directly via pure-Rust fatfs.",
        summary.boot_part_start_lba,
        part_len / (1024 * 1024)
    ));

    let part_stream = SectorAlignedPartition::new(file, part_start, part_len)?;
    let fs = FileSystem::new(part_stream, FsOptions::new())
        .context("Failed to mount FAT32 bootfs via fatfs")?;

    {
        let root = fs.root_dir();

        // 1. Touch `ssh` flag file
        overwrite_fat_file(&root, "ssh", b"")?;
        log("Wrote bootfs/ssh".to_string());

        // 2. Patch `cmdline.txt` with cfg80211.ieee80211_regdom=<CC>
        if let Ok(mut cmd_file) = root.open_file("cmdline.txt") {
            let mut existing = String::new();
            cmd_file.read_to_string(&mut existing)?;
            drop(cmd_file);
            let patched = patch_cmdline(&existing, &cfg.wifi_country);
            overwrite_fat_file(&root, "cmdline.txt", patched.as_bytes())?;
            log(format!(
                "Patched bootfs/cmdline.txt with cfg80211.ieee80211_regdom={}",
                cfg.wifi_country.to_uppercase()
            ));
        }

        // 3. Write `network-config` (Netplan v2)
        let net_yaml = render_network_config(cfg)?;
        overwrite_fat_file(&root, "network-config", net_yaml.as_bytes())?;
        log(format!(
            "Wrote bootfs/network-config (eth0 DHCP + {} Wi-Fi network(s))",
            cfg.wifi_networks.len()
        ));

        // 4. Write `user-data` (#cloud-config)
        let ud_yaml = render_user_data(cfg, pass_hash)?;
        overwrite_fat_file(&root, "user-data", ud_yaml.as_bytes())?;
        log(format!(
            "Wrote bootfs/user-data (user='{}', host='{}', SSH enabled)",
            cfg.username, cfg.hostname
        ));
    }

    fs.unmount().context("Failed to flush/unmount FAT32 bootfs")?;
    Ok(())
}

/// Execute the complete flash + headless configuration pipeline, sending live updates via `tx`.
pub fn run_flash_job(
    image: ImageEntry,
    drive: DriveInfo,
    cfg: PiConfig,
    tx: Sender<FlashEvent>,
) {
    let res = run_flash_job_inner(&image, &drive, &cfg, &tx);
    match res {
        Ok(()) => {
            let _ = tx.send(FlashEvent::Finished);
        }
        Err(e) => {
            let _ = tx.send(FlashEvent::Failed(format!("{:#}", e)));
        }
    }
}

fn run_flash_job_inner(
    image: &ImageEntry,
    drive: &DriveInfo,
    cfg: &PiConfig,
    tx: &Sender<FlashEvent>,
) -> Result<()> {
    let _ = tx.send(FlashEvent::Stage("Preparing credentials & unmounting drive".into()));
    let _ = tx.send(FlashEvent::Log("Generating SHA-512 password hash...".into()));
    let pass_hash = hash_password_sha512(&cfg.password)?;

    let _ = tx.send(FlashEvent::Log(format!(
        "Unmounting existing partitions on {}...",
        drive.device_path
    )));
    unmount_drive(drive)?;

    let _ = tx.send(FlashEvent::Stage(format!(
        "Flashing {} to {}",
        image.file_name, drive.device_path
    )));

    let src_file = File::open(&image.path)
        .with_context(|| format!("Failed to open image {}", image.path.display()))?;
    let mut reader: Box<dyn Read> = match image.format {
        ImageFormat::RawImg => Box::new(src_file),
        ImageFormat::XzImg => Box::new(XzDecoder::new(src_file)),
        ImageFormat::GzImg => Box::new(GzDecoder::new(src_file)),
        ImageFormat::UnsupportedArchive => {
            return Err(anyhow!("Selected file is not a flashable raw disk image"));
        }
    };

    let (mut dst, direct_io) = open_raw_device_for_flash(&drive.device_path)?;
    let _ = tx.send(FlashEvent::Log(format!(
        "Opened {} ({} 1 MiB chunks)",
        drive.device_path,
        if direct_io { "direct/unbuffered I/O," } else { "buffered I/O," }
    )));

    let total_est = image
        .estimated_uncompressed_bytes
        .unwrap_or(image.compressed_bytes);
    let mut buf = AlignedBuffer::new(CHUNK_SIZE, ALIGNMENT)?;
    let mut total_written: u64 = 0;
    let start = Instant::now();
    let mut last_report = Instant::now();

    loop {
        let slice = buf.as_mut_slice();
        let n = read_full_chunk(&mut reader, slice).context("Error decompressing image")?;
        if n == 0 {
            break;
        }

        let write_len = if direct_io && n % ALIGNMENT != 0 {
            let aligned = ((n + ALIGNMENT - 1) / ALIGNMENT) * ALIGNMENT;
            slice[n..aligned].fill(0);
            aligned
        } else {
            n
        };

        dst.write_all(&slice[..write_len])
            .with_context(|| format!("Write error on {} at {} MiB", drive.device_path, total_written / (1024 * 1024)))?;
        if !direct_io && total_written % (8 * 1024 * 1024) == 0 {
            let _ = dst.sync_data();
        }

        total_written += n as u64;
        if last_report.elapsed().as_millis() >= 200 {
            let secs = start.elapsed().as_secs_f64().max(0.001);
            let mbps = (total_written as f64 / (1024.0 * 1024.0)) / secs;
            let _ = tx.send(FlashEvent::Progress {
                bytes_written: total_written,
                total_bytes: total_est.max(total_written),
                mb_per_sec: mbps,
            });
            last_report = Instant::now();
        }
    }

    dst.flush()?;
    dst.sync_all()?;
    drop(dst);

    let secs = start.elapsed().as_secs_f64().max(0.001);
    let mbps = (total_written as f64 / (1024.0 * 1024.0)) / secs;
    let _ = tx.send(FlashEvent::Progress {
        bytes_written: total_written,
        total_bytes: total_written,
        mb_per_sec: mbps,
    });
    let _ = tx.send(FlashEvent::Log(format!(
        "Flashed {:.2} GiB in {:.1}s ({:.1} MiB/s).",
        total_written as f64 / (1024.0 * 1024.0 * 1024.0),
        secs,
        mbps
    )));

    // Step 2: Inject cloud-init + Netplan + SSH directly into FAT32 bootfs
    let _ = tx.send(FlashEvent::Stage("Writing headless SSH & Wi-Fi config to bootfs".into()));
    let config_dev = if cfg!(target_os = "macos") {
        drive.os_disk_id.as_str()
    } else {
        drive.device_path.as_str()
    };
    inject_headless_config(Path::new(config_dev), cfg, &pass_hash, |msg| {
        let _ = tx.send(FlashEvent::Log(msg));
    })?;

    // Step 3: Flush & eject
    let _ = tx.send(FlashEvent::Stage("Flushing buffers & safely ejecting drive".into()));
    post_flash_sync_and_eject(drive);
    let _ = tx.send(FlashEvent::Log(
        "All buffers flushed. Safe to remove the microSD card and boot your Raspberry Pi 4!".into(),
    ));

    Ok(())
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::wifi::WifiNetwork;
    use tempfile::NamedTempFile;

    #[test]
    fn injects_headless_config_into_mbr_fat32_image() {
        // Create a tiny disk image: 1 MiB offset + 33 MiB FAT32 partition
        let part_start_lba: u64 = 2048; // 1 MiB
        let part_sectors: u64 = 67584; // 33 MiB (minimum size for FAT32)
        let total_size = (part_start_lba + part_sectors) * 512;

        let tmp = NamedTempFile::new().unwrap();
        tmp.as_file().set_len(total_size).unwrap();

        // Write valid MBR with partition 1 = FAT32 LBA (0x0C)
        let mut mbr = [0u8; 512];
        mbr[510] = 0x55;
        mbr[511] = 0xAA;
        mbr[446 + 4] = 0x0C;
        mbr[446 + 8..446 + 12].copy_from_slice(&(part_start_lba as u32).to_le_bytes());
        mbr[446 + 12..446 + 16].copy_from_slice(&(part_sectors as u32).to_le_bytes());
        {
            let mut f = OpenOptions::new().read(true).write(true).open(tmp.path()).unwrap();
            f.write_all(&mbr).unwrap();
            f.sync_all().unwrap();
        }

        // Format partition 1 as FAT32 and seed cmdline.txt
        {
            let f = OpenOptions::new().read(true).write(true).open(tmp.path()).unwrap();
            let mut slice =
                SectorAlignedPartition::new(f, part_start_lba * 512, part_sectors * 512).unwrap();
            fatfs::format_volume(&mut slice, fatfs::FormatVolumeOptions::new().fat_type(fatfs::FatType::Fat32)).unwrap();
            let fs = FileSystem::new(slice, FsOptions::new()).unwrap();
            {
                let root = fs.root_dir();
                let mut cmd = root.create_file("cmdline.txt").unwrap();
                cmd.write_all(b"console=tty1 root=PARTUUID=1234-02 rootwait resize\n").unwrap();
            }
            fs.unmount().unwrap();
        }

        let cfg = PiConfig {
            username: "rodentcam".into(),
            password: "testpassword".into(),
            hostname: "rpbpi4".into(),
            wifi_country: "LK".into(),
            timezone: "Asia/Colombo".into(),
            include_ssh_key: false,
            ssh_pubkey: None,
            wifi_networks: vec![WifiNetwork {
                ssid: "Think Tank Technologies".into(),
                password: "mypassword".into(),
            }],
        };
        let hash = hash_password_sha512(&cfg.password).unwrap();
        inject_headless_config(tmp.path(), &cfg, &hash, |_| {}).unwrap();

        // Reopen and verify all 4 files were written properly
        let f = OpenOptions::new().read(true).write(true).open(tmp.path()).unwrap();
        let slice = SectorAlignedPartition::new(f, part_start_lba * 512, part_sectors * 512).unwrap();
        let fs = FileSystem::new(slice, FsOptions::new()).unwrap();
        let root = fs.root_dir();

        assert!(root.open_file("ssh").is_ok());

        let mut cmdline = String::new();
        root.open_file("cmdline.txt").unwrap().read_to_string(&mut cmdline).unwrap();
        assert!(cmdline.contains("cfg80211.ieee80211_regdom=LK"));

        let mut netcfg = String::new();
        root.open_file("network-config").unwrap().read_to_string(&mut netcfg).unwrap();
        assert!(netcfg.contains("Think Tank Technologies"));
        assert!(netcfg.contains("regulatory-domain: LK"));

        let mut userdata = String::new();
        root.open_file("user-data").unwrap().read_to_string(&mut userdata).unwrap();
        assert!(userdata.starts_with("#cloud-config\n"));
        assert!(userdata.contains("rodentcam"));
        assert!(userdata.contains("rpbpi4"));
    }
}
