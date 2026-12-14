use crate::config::{
    detect_local_ssh_pubkey, validate_country_code, validate_hostname, validate_username, PiConfig,
};
use crate::drives::{is_elevated, list_removable_drives, DriveInfo};
use crate::flasher::{run_flash_job, FlashEvent};
use crate::image::{find_images_dir, scan_images, Compatibility, ImageEntry};
use crate::wifi::{import_saved_wifi_networks, WifiNetwork};
use crossterm::event::{KeyCode, KeyEvent, KeyModifiers};
use std::path::PathBuf;
use std::sync::mpsc::{self, Receiver};
use std::thread;

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum Step {
    SelectImage,
    SelectDrive,
    AccountConfig,
    WifiConfig,
    ConfirmFlash,
    Flashing,
}

impl Step {
    pub fn index(&self) -> usize {
        match self {
            Self::SelectImage => 0,
            Self::SelectDrive => 1,
            Self::AccountConfig => 2,
            Self::WifiConfig => 3,
            Self::ConfirmFlash => 4,
            Self::Flashing => 5,
        }
    }
}

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum AccountField {
    Username,
    Password,
    ConfirmPassword,
    Hostname,
    WifiCountry,
    Timezone,
    IncludeSshKey,
}

impl AccountField {
    pub const ALL: [AccountField; 7] = [
        Self::Username,
        Self::Password,
        Self::ConfirmPassword,
        Self::Hostname,
        Self::WifiCountry,
        Self::Timezone,
        Self::IncludeSshKey,
    ];

    pub fn next(self) -> Self {
        let idx = Self::ALL.iter().position(|&f| f == self).unwrap_or(0);
        Self::ALL[(idx + 1) % Self::ALL.len()]
    }

    pub fn prev(self) -> Self {
        let idx = Self::ALL.iter().position(|&f| f == self).unwrap_or(0);
        Self::ALL[(idx + Self::ALL.len() - 1) % Self::ALL.len()]
    }
}

#[derive(Debug, Clone)]
pub struct WifiModal {
    pub editing_index: Option<usize>,
    pub ssid: String,
    pub password: String,
    pub focus_password: bool,
}

#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum FlashState {
    Running,
    Done,
    Failed,
}

pub struct App {
    pub should_quit: bool,
    pub step: Step,
    pub elevated: bool,

    // Step 1: Images
    pub images_dir: PathBuf,
    pub images: Vec<ImageEntry>,
    pub selected_image: usize,

    // Step 2: Drives
    pub drives: Vec<DriveInfo>,
    pub selected_drive: usize,

    // Step 3: Account & System
    pub username: String,
    pub password: String,
    pub confirm_password: String,
    pub hostname: String,
    pub wifi_country: String,
    pub timezone: String,
    pub include_ssh_key: bool,
    pub ssh_pubkey: Option<String>,
    pub ssh_pubkey_path: Option<PathBuf>,
    pub account_field: AccountField,
    pub show_passwords: bool,

    // Step 4: Wi-Fi
    pub wifi_networks: Vec<WifiNetwork>,
    pub selected_wifi: usize,
    pub wifi_modal: Option<WifiModal>,

    // Step 5: Confirm
    pub confirm_input: String,

    // Step 6: Flashing
    pub flash_state: FlashState,
    pub flash_stage: String,
    pub flash_bytes_written: u64,
    pub flash_total_bytes: u64,
    pub flash_mb_per_sec: f64,
    pub flash_logs: Vec<String>,
    pub flash_error: Option<String>,
    flash_rx: Option<Receiver<FlashEvent>>,

    // Transient status / error message
    pub status_msg: Option<(String, bool)>, // (message, is_error)
}

impl App {
    pub fn new(images_dir_override: Option<PathBuf>) -> Self {
        let images_dir = find_images_dir(images_dir_override);
        let images = scan_images(&images_dir).unwrap_or_default();
        let drives = list_removable_drives().unwrap_or_default();
        let elevated = is_elevated();
        let (ssh_pubkey_path, ssh_pubkey) = match detect_local_ssh_pubkey() {
            Some((p, k)) => (Some(p), Some(k)),
            None => (None, None),
        };
        let include_ssh_key = ssh_pubkey.is_some();

        Self {
            should_quit: false,
            step: Step::SelectImage,
            elevated,
            images_dir,
            images,
            selected_image: 0,
            drives,
            selected_drive: 0,
            username: "rodentcam".to_string(),
            password: String::new(),
            confirm_password: String::new(),
            hostname: "rpbpi4".to_string(),
            wifi_country: "LK".to_string(),
            timezone: "Asia/Colombo".to_string(),
            include_ssh_key,
            ssh_pubkey,
            ssh_pubkey_path,
            account_field: AccountField::Username,
            show_passwords: false,
            wifi_networks: Vec::new(),
            selected_wifi: 0,
            wifi_modal: None,
            confirm_input: String::new(),
            flash_state: FlashState::Running,
            flash_stage: String::new(),
            flash_bytes_written: 0,
            flash_total_bytes: 0,
            flash_mb_per_sec: 0.0,
            flash_logs: Vec::new(),
            flash_error: None,
            flash_rx: None,
            status_msg: None,
        }
    }

    pub fn set_info(&mut self, msg: impl Into<String>) {
        self.status_msg = Some((msg.into(), false));
    }

    pub fn set_error(&mut self, msg: impl Into<String>) {
        self.status_msg = Some((msg.into(), true));
    }

    pub fn clear_status(&mut self) {
        self.status_msg = None;
    }

    pub fn current_image(&self) -> Option<&ImageEntry> {
        self.images.get(self.selected_image)
    }

    pub fn current_drive(&self) -> Option<&DriveInfo> {
        self.drives.get(self.selected_drive)
    }

    pub fn refresh_images(&mut self) {
        match scan_images(&self.images_dir) {
            Ok(list) => {
                let count = list.len();
                self.images = list;
                if self.selected_image >= self.images.len() {
                    self.selected_image = 0;
                }
                self.set_info(format!(
                    "Scanned {}: found {} file(s).",
                    self.images_dir.display(),
                    count
                ));
            }
            Err(e) => self.set_error(format!("Failed to scan images/: {}", e)),
        }
    }

    pub fn refresh_drives(&mut self) {
        match list_removable_drives() {
            Ok(list) => {
                let count = list.len();
                self.drives = list;
                if self.selected_drive >= self.drives.len() {
                    self.selected_drive = 0;
                }
                self.set_info(format!("Detected {} removable drive(s).", count));
            }
            Err(e) => self.set_error(format!("Failed to list drives: {}", e)),
        }
    }

    pub fn poll_flash_events(&mut self) {
        let mut disconnect = false;
        if let Some(rx) = &self.flash_rx {
            while let Ok(ev) = rx.try_recv() {
                match ev {
                    FlashEvent::Log(line) => self.flash_logs.push(line),
                    FlashEvent::Stage(stage) => self.flash_stage = stage,
                    FlashEvent::Progress {
                        bytes_written,
                        total_bytes,
                        mb_per_sec,
                    } => {
                        self.flash_bytes_written = bytes_written;
                        self.flash_total_bytes = total_bytes;
                        self.flash_mb_per_sec = mb_per_sec;
                    }
                    FlashEvent::Finished => {
                        self.flash_state = FlashState::Done;
                        self.flash_stage = "Completed successfully!".to_string();
                        disconnect = true;
                    }
                    FlashEvent::Failed(err) => {
                        self.flash_state = FlashState::Failed;
                        self.flash_stage = "Flashing failed".to_string();
                        self.flash_error = Some(err.clone());
                        self.flash_logs.push(format!("ERROR: {}", err));
                        disconnect = true;
                    }
                }
            }
        }
        if disconnect {
            self.flash_rx = None;
        }
    }

    pub fn handle_key(&mut self, key: KeyEvent) {
        // Global Ctrl+C exit (except while actively writing to disk)
        if key.modifiers.contains(KeyModifiers::CONTROL) && key.code == KeyCode::Char('c') {
            if self.step == Step::Flashing && self.flash_state == FlashState::Running {
                self.set_error("Wait for flashing to finish to avoid corrupting the SD card!");
            } else {
                self.should_quit = true;
            }
            return;
        }

        if self.wifi_modal.is_some() {
            self.handle_wifi_modal_key(key);
            return;
        }

        match self.step {
            Step::SelectImage => self.handle_select_image_key(key),
            Step::SelectDrive => self.handle_select_drive_key(key),
            Step::AccountConfig => self.handle_account_key(key),
            Step::WifiConfig => self.handle_wifi_key(key),
            Step::ConfirmFlash => self.handle_confirm_key(key),
            Step::Flashing => self.handle_flashing_key(key),
        }
    }

    fn handle_select_image_key(&mut self, key: KeyEvent) {
        match key.code {
            KeyCode::Char('q') => self.should_quit = true,
            KeyCode::Char('r') => self.refresh_images(),
            KeyCode::Up | KeyCode::Char('k') => {
                self.clear_status();
                if !self.images.is_empty() {
                    self.selected_image = self.selected_image.saturating_sub(1);
                }
            }
            KeyCode::Down | KeyCode::Char('j') => {
                self.clear_status();
                if !self.images.is_empty() && self.selected_image + 1 < self.images.len() {
                    self.selected_image += 1;
                }
            }
            KeyCode::Enter => {
                let Some(img) = self.current_image() else {
                    self.set_error(format!(
                        "No images found in {}. Place a Raspberry Pi OS .img or .img.xz file there and press 'r'.",
                        self.images_dir.display()
                    ));
                    return;
                };
                if img.compatibility == Compatibility::Incompatible {
                    self.set_error(format!(
                        "Cannot proceed: '{}' is NOT a compatible raw Raspberry Pi OS disk image.",
                        img.file_name
                    ));
                    return;
                }
                self.clear_status();
                self.refresh_drives();
                self.clear_status();
                self.step = Step::SelectDrive;
            }
            _ => {}
        }
    }

    fn handle_select_drive_key(&mut self, key: KeyEvent) {
        match key.code {
            KeyCode::Char('q') => self.should_quit = true,
            KeyCode::Esc => {
                self.clear_status();
                self.step = Step::SelectImage;
            }
            KeyCode::Char('r') => self.refresh_drives(),
            KeyCode::Up | KeyCode::Char('k') => {
                self.clear_status();
                if !self.drives.is_empty() {
                    self.selected_drive = self.selected_drive.saturating_sub(1);
                }
            }
            KeyCode::Down | KeyCode::Char('j') => {
                self.clear_status();
                if !self.drives.is_empty() && self.selected_drive + 1 < self.drives.len() {
                    self.selected_drive += 1;
                }
            }
            KeyCode::Enter => {
                if self.drives.is_empty() {
                    self.set_error(
                        "No removable USB/SD drive detected. Insert your microSD reader and press 'r'.",
                    );
                    return;
                }
                self.clear_status();
                self.step = Step::AccountConfig;
            }
            _ => {}
        }
    }

    fn handle_account_key(&mut self, key: KeyEvent) {
        match key.code {
            KeyCode::Esc => {
                self.clear_status();
                self.step = Step::SelectDrive;
            }
            KeyCode::F(2) => {
                self.show_passwords = !self.show_passwords;
            }
            KeyCode::Tab | KeyCode::Down => {
                self.account_field = self.account_field.next();
            }
            KeyCode::BackTab | KeyCode::Up => {
                self.account_field = self.account_field.prev();
            }
            KeyCode::Enter => {
                if let Err(e) = validate_username(self.username.trim()) {
                    self.set_error(e.to_string());
                    self.account_field = AccountField::Username;
                    return;
                }
                if self.password.is_empty() {
                    self.set_error("Password cannot be empty.");
                    self.account_field = AccountField::Password;
                    return;
                }
                if self.password != self.confirm_password {
                    self.set_error("Passwords do not match.");
                    self.account_field = AccountField::ConfirmPassword;
                    return;
                }
                if let Err(e) = validate_hostname(self.hostname.trim()) {
                    self.set_error(e.to_string());
                    self.account_field = AccountField::Hostname;
                    return;
                }
                if let Err(e) = validate_country_code(self.wifi_country.trim()) {
                    self.set_error(e.to_string());
                    self.account_field = AccountField::WifiCountry;
                    return;
                }
                if self.timezone.trim().is_empty() {
                    self.set_error("Timezone cannot be empty (e.g. Asia/Colombo or UTC).");
                    self.account_field = AccountField::Timezone;
                    return;
                }
                self.clear_status();
                self.step = Step::WifiConfig;
            }
            KeyCode::Char(' ') if self.account_field == AccountField::IncludeSshKey => {
                if self.ssh_pubkey.is_some() {
                    self.include_ssh_key = !self.include_ssh_key;
                } else {
                    self.set_info("No ~/.ssh/id_ed25519.pub or id_rsa.pub found; password SSH will be enabled.");
                }
            }
            KeyCode::Backspace => {
                self.active_account_string_mut().map(|s| s.pop());
            }
            KeyCode::Char(c) => {
                let field = self.account_field;
                if field == AccountField::IncludeSshKey {
                    return;
                }
                if let Some(target) = self.active_account_string_mut() {
                    if field == AccountField::WifiCountry && target.len() >= 2 {
                        return;
                    }
                    let ch = if field == AccountField::WifiCountry {
                        c.to_ascii_uppercase()
                    } else {
                        c
                    };
                    target.push(ch);
                }
            }
            _ => {}
        }
    }

    fn active_account_string_mut(&mut self) -> Option<&mut String> {
        match self.account_field {
            AccountField::Username => Some(&mut self.username),
            AccountField::Password => Some(&mut self.password),
            AccountField::ConfirmPassword => Some(&mut self.confirm_password),
            AccountField::Hostname => Some(&mut self.hostname),
            AccountField::WifiCountry => Some(&mut self.wifi_country),
            AccountField::Timezone => Some(&mut self.timezone),
            AccountField::IncludeSshKey => None,
        }
    }

    fn handle_wifi_key(&mut self, key: KeyEvent) {
        match key.code {
            KeyCode::Esc => {
                self.clear_status();
                self.step = Step::AccountConfig;
            }
            KeyCode::F(2) => {
                self.show_passwords = !self.show_passwords;
            }
            KeyCode::Up | KeyCode::Char('k') => {
                if !self.wifi_networks.is_empty() {
                    self.selected_wifi = self.selected_wifi.saturating_sub(1);
                }
            }
            KeyCode::Down | KeyCode::Char('j') => {
                if !self.wifi_networks.is_empty()
                    && self.selected_wifi + 1 < self.wifi_networks.len()
                {
                    self.selected_wifi += 1;
                }
            }
            KeyCode::Char('a') => {
                self.clear_status();
                self.wifi_modal = Some(WifiModal {
                    editing_index: None,
                    ssid: String::new(),
                    password: String::new(),
                    focus_password: false,
                });
            }
            KeyCode::Char('e') => {
                if let Some(net) = self.wifi_networks.get(self.selected_wifi).cloned() {
                    self.clear_status();
                    self.wifi_modal = Some(WifiModal {
                        editing_index: Some(self.selected_wifi),
                        ssid: net.ssid,
                        password: net.password,
                        focus_password: false,
                    });
                }
            }
            KeyCode::Char('d') | KeyCode::Delete => {
                if !self.wifi_networks.is_empty() {
                    let removed = self.wifi_networks.remove(self.selected_wifi);
                    if self.selected_wifi >= self.wifi_networks.len() && self.selected_wifi > 0 {
                        self.selected_wifi -= 1;
                    }
                    self.set_info(format!("Removed Wi-Fi network '{}'.", removed.ssid));
                }
            }
            KeyCode::Char('i') => match import_saved_wifi_networks() {
                Ok((imported, msg)) => {
                    for net in imported {
                        if !self.wifi_networks.iter().any(|w| w.ssid == net.ssid) {
                            self.wifi_networks.push(net);
                        }
                    }
                    self.set_info(msg);
                }
                Err(e) => self.set_error(format!("Wi-Fi import failed: {}", e)),
            },
            KeyCode::Enter => {
                self.clear_status();
                self.confirm_input.clear();
                self.step = Step::ConfirmFlash;
            }
            _ => {}
        }
    }

    fn handle_wifi_modal_key(&mut self, key: KeyEvent) {
        let Some(modal) = &mut self.wifi_modal else {
            return;
        };
        match key.code {
            KeyCode::Esc => {
                self.wifi_modal = None;
            }
            KeyCode::Tab | KeyCode::BackTab | KeyCode::Up | KeyCode::Down => {
                modal.focus_password = !modal.focus_password;
            }
            KeyCode::F(2) => {
                self.show_passwords = !self.show_passwords;
            }
            KeyCode::Backspace => {
                if modal.focus_password {
                    modal.password.pop();
                } else {
                    modal.ssid.pop();
                }
            }
            KeyCode::Char(c) => {
                if modal.focus_password {
                    modal.password.push(c);
                } else {
                    modal.ssid.push(c);
                }
            }
            KeyCode::Enter => {
                let ssid = modal.ssid.trim().to_string();
                let password = modal.password.clone();
                let editing = modal.editing_index;
                if ssid.is_empty() {
                    self.set_error("Wi-Fi SSID cannot be empty.");
                    return;
                }
                let net = WifiNetwork { ssid, password };
                if let Some(idx) = editing {
                    if let Some(slot) = self.wifi_networks.get_mut(idx) {
                        *slot = net;
                    }
                } else {
                    self.wifi_networks.push(net);
                    self.selected_wifi = self.wifi_networks.len().saturating_sub(1);
                }
                self.wifi_modal = None;
                self.clear_status();
            }
            _ => {}
        }
    }

    fn handle_confirm_key(&mut self, key: KeyEvent) {
        match key.code {
            KeyCode::Esc => {
                self.clear_status();
                self.confirm_input.clear();
                self.step = Step::WifiConfig;
            }
            KeyCode::Backspace => {
                self.confirm_input.pop();
            }
            KeyCode::Char(c) => {
                if self.confirm_input.len() < 8 {
                    self.confirm_input.push(c.to_ascii_uppercase());
                }
            }
            KeyCode::Enter => {
                if self.confirm_input.trim() != "YES" {
                    self.set_error("Type YES and press Enter to confirm erasing the target drive and start flashing.");
                    return;
                }
                if !self.elevated {
                    self.set_error(if cfg!(windows) {
                        "Administrator privileges are required to write to PhysicalDrive. Re-run in an elevated terminal."
                    } else {
                        "Root privileges are required to write raw block devices. Re-run with: sudo ./target/release/flash_tui"
                    });
                    return;
                }
                self.start_flashing();
            }
            _ => {}
        }
    }

    fn handle_flashing_key(&mut self, key: KeyEvent) {
        if self.flash_state != FlashState::Running {
            match key.code {
                KeyCode::Char('q') | KeyCode::Enter | KeyCode::Esc => {
                    self.should_quit = true;
                }
                _ => {}
            }
        }
    }

    fn start_flashing(&mut self) {
        let Some(image) = self.current_image().cloned() else {
            self.set_error("No image selected.");
            return;
        };
        let Some(drive) = self.current_drive().cloned() else {
            self.set_error("No drive selected.");
            return;
        };

        let cfg = PiConfig {
            username: self.username.trim().to_string(),
            password: self.password.clone(),
            hostname: self.hostname.trim().to_string(),
            wifi_country: self.wifi_country.trim().to_uppercase(),
            timezone: self.timezone.trim().to_string(),
            include_ssh_key: self.include_ssh_key,
            ssh_pubkey: self.ssh_pubkey.clone(),
            wifi_networks: self.wifi_networks.clone(),
        };

        let (tx, rx) = mpsc::channel();
        self.flash_rx = Some(rx);
        self.flash_state = FlashState::Running;
        self.flash_stage = "Starting flash job...".to_string();
        self.flash_bytes_written = 0;
        self.flash_total_bytes = image
            .estimated_uncompressed_bytes
            .unwrap_or(image.compressed_bytes);
        self.flash_mb_per_sec = 0.0;
        self.flash_logs.clear();
        self.flash_error = None;
        self.clear_status();
        self.step = Step::Flashing;

        thread::spawn(move || {
            run_flash_job(image, drive, cfg, tx);
        });
    }
}
