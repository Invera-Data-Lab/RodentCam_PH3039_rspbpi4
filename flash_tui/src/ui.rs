use crate::app::{AccountField, App, FlashState, Step};
use crate::image::{format_bytes, Compatibility};
use ratatui::layout::{Alignment, Constraint, Direction, Layout, Rect};
use ratatui::style::{Color, Modifier, Style};
use ratatui::text::{Line, Span};
use ratatui::widgets::{Block, Borders, Clear, Gauge, List, ListItem, ListState, Paragraph, Wrap};
use ratatui::Frame;

pub fn draw(f: &mut Frame, app: &App) {
    let chunks = Layout::default()
        .direction(Direction::Vertical)
        .margin(1)
        .constraints([
            Constraint::Length(3), // Title & Stepper
            Constraint::Min(14),   // Main content
            Constraint::Length(3), // Status / Keybindings footer
        ])
        .split(f.area());

    draw_header(f, app, chunks[0]);

    match app.step {
        Step::SelectImage => draw_select_image(f, app, chunks[1]),
        Step::SelectDrive => draw_select_drive(f, app, chunks[1]),
        Step::AccountConfig => draw_account_config(f, app, chunks[1]),
        Step::WifiConfig => draw_wifi_config(f, app, chunks[1]),
        Step::ConfirmFlash => draw_confirm_flash(f, app, chunks[1]),
        Step::Flashing => draw_flashing(f, app, chunks[1]),
    }

    draw_footer(f, app, chunks[2]);

    if let Some(modal) = &app.wifi_modal {
        draw_wifi_modal(f, app, modal);
    }
}

fn draw_header(f: &mut Frame, app: &App, area: Rect) {
    let steps = [
        "1. Image",
        "2. Drive",
        "3. Account",
        "4. Wi-Fi",
        "5. Review",
        "6. Flash",
    ];
    let cur = app.step.index();
    let mut spans = vec![Span::styled(
        " RodentCam Pi4 Flasher ",
        Style::default()
            .fg(Color::Black)
            .bg(Color::Cyan)
            .add_modifier(Modifier::BOLD),
    )];
    spans.push(Span::raw("  "));

    for (i, label) in steps.iter().enumerate() {
        let style = if i == cur {
            Style::default()
                .fg(Color::Yellow)
                .add_modifier(Modifier::BOLD | Modifier::UNDERLINED)
        } else if i < cur {
            Style::default().fg(Color::Green)
        } else {
            Style::default().fg(Color::DarkGray)
        };
        let prefix = if i < cur { "✓ " } else { "" };
        spans.push(Span::styled(format!("{}{}", prefix, label), style));
        if i + 1 < steps.len() {
            spans.push(Span::styled(" › ", Style::default().fg(Color::DarkGray)));
        }
    }

    spans.push(Span::raw("   "));
    if app.elevated {
        spans.push(Span::styled(
            " ELEVATED ",
            Style::default()
                .fg(Color::Black)
                .bg(Color::Green)
                .add_modifier(Modifier::BOLD),
        ));
    } else {
        spans.push(Span::styled(
            " READ-ONLY (need sudo/Admin to flash) ",
            Style::default()
                .fg(Color::Black)
                .bg(Color::Yellow)
                .add_modifier(Modifier::BOLD),
        ));
    }

    let bar = Paragraph::new(Line::from(spans)).block(
        Block::default()
            .borders(Borders::ALL)
            .border_style(Style::default().fg(Color::Cyan)),
    );
    f.render_widget(bar, area);
}

fn draw_select_image(f: &mut Frame, app: &App, area: Rect) {
    let parts = Layout::default()
        .direction(Direction::Vertical)
        .constraints([Constraint::Min(8), Constraint::Length(8)])
        .split(area);

    let title = format!(
        " Step 1: Select OS Image (auto-scanned: {}) ",
        app.images_dir.display()
    );

    if app.images.is_empty() {
        let empty = Paragraph::new(vec![
            Line::from(""),
            Line::from(Span::styled(
                "No OS image files found in the images/ directory.",
                Style::default().fg(Color::Yellow).add_modifier(Modifier::BOLD),
            )),
            Line::from(""),
            Line::from(format!(
                "Place a Raspberry Pi OS Lite (.img or .img.xz) file in: {}",
                app.images_dir.display()
            )),
            Line::from("Then press 'r' to rescan."),
        ])
        .alignment(Alignment::Center)
        .block(Block::default().title(title).borders(Borders::ALL));
        f.render_widget(empty, parts[0]);
    } else {
        let items: Vec<ListItem> = app
            .images
            .iter()
            .map(|img| {
                let (badge, badge_color) = match img.compatibility {
                    Compatibility::Compatible => ("[COMPATIBLE]  ", Color::Green),
                    Compatibility::CompatibleWithWarning => ("[WARNING]     ", Color::Yellow),
                    Compatibility::Incompatible => ("[INCOMPATIBLE]", Color::Red),
                };
                let line = Line::from(vec![
                    Span::styled(
                        badge,
                        Style::default().fg(badge_color).add_modifier(Modifier::BOLD),
                    ),
                    Span::raw("  "),
                    Span::styled(
                        &img.file_name,
                        Style::default().add_modifier(Modifier::BOLD),
                    ),
                    Span::styled(
                        format!("  ({})", format_bytes(img.compressed_bytes)),
                        Style::default().fg(Color::Gray),
                    ),
                ]);
                ListItem::new(line)
            })
            .collect();

        let mut state = ListState::default();
        state.select(Some(app.selected_image));

        let list = List::new(items)
            .block(Block::default().title(title).borders(Borders::ALL))
            .highlight_style(
                Style::default()
                    .bg(Color::DarkGray)
                    .add_modifier(Modifier::BOLD),
            )
            .highlight_symbol("▶ ");
        f.render_stateful_widget(list, parts[0], &mut state);
    }

    // Inspector panel
    let detail_lines = if let Some(img) = app.current_image() {
        let status_color = match img.compatibility {
            Compatibility::Compatible => Color::Green,
            Compatibility::CompatibleWithWarning => Color::Yellow,
            Compatibility::Incompatible => Color::Red,
        };
        let uncompressed = img
            .estimated_uncompressed_bytes
            .map(format_bytes)
            .unwrap_or_else(|| "N/A".to_string());
        vec![
            Line::from(vec![
                Span::styled("Detected OS : ", Style::default().fg(Color::Cyan)),
                Span::styled(
                    &img.detected_os,
                    Style::default()
                        .fg(status_color)
                        .add_modifier(Modifier::BOLD),
                ),
            ]),
            Line::from(vec![
                Span::styled("Format      : ", Style::default().fg(Color::Cyan)),
                Span::raw(format!(
                    "{}  |  File: {}  |  Uncompressed: ~{}",
                    img.format.label(),
                    format_bytes(img.compressed_bytes),
                    uncompressed
                )),
            ]),
            Line::from(vec![
                Span::styled("Validation  : ", Style::default().fg(Color::Cyan)),
                Span::styled(&img.detail, Style::default().fg(status_color)),
            ]),
        ]
    } else {
        vec![Line::from("Select an image to view compatibility details.")]
    };

    let inspector = Paragraph::new(detail_lines)
        .wrap(Wrap { trim: true })
        .block(
            Block::default()
                .title(" Raspberry Pi OS Compatibility Check ")
                .borders(Borders::ALL),
        );
    f.render_widget(inspector, parts[1]);
}

fn draw_select_drive(f: &mut Frame, app: &App, area: Rect) {
    let title = " Step 2: Select Target microSD / USB Drive (system disks excluded) ";

    if app.drives.is_empty() {
        let empty = Paragraph::new(vec![
            Line::from(""),
            Line::from(Span::styled(
                "No removable USB / microSD drives detected.",
                Style::default().fg(Color::Yellow).add_modifier(Modifier::BOLD),
            )),
            Line::from(""),
            Line::from("Plug in your microSD card reader and press 'r' to refresh."),
        ])
        .alignment(Alignment::Center)
        .block(Block::default().title(title).borders(Borders::ALL));
        f.render_widget(empty, area);
        return;
    }

    let items: Vec<ListItem> = app
        .drives
        .iter()
        .map(|d| {
            let mounts = if d.mount_points.is_empty() {
                "unmounted".to_string()
            } else {
                format!("mounted: {}", d.mount_points.join(", "))
            };
            let line = Line::from(vec![
                Span::styled(
                    format!("{:<18}", d.device_path),
                    Style::default()
                        .fg(Color::Cyan)
                        .add_modifier(Modifier::BOLD),
                ),
                Span::styled(
                    format!("{:<10}", format_bytes(d.size_bytes)),
                    Style::default().fg(Color::Yellow),
                ),
                Span::raw(format!("  {}  ", d.model)),
                Span::styled(
                    format!("[{}] ({})", d.bus_info, mounts),
                    Style::default().fg(Color::Gray),
                ),
            ]);
            ListItem::new(line)
        })
        .collect();

    let mut state = ListState::default();
    state.select(Some(app.selected_drive));

    let list = List::new(items)
        .block(Block::default().title(title).borders(Borders::ALL))
        .highlight_style(
            Style::default()
                .bg(Color::DarkGray)
                .add_modifier(Modifier::BOLD),
        )
        .highlight_symbol("▶ ");
    f.render_stateful_widget(list, area, &mut state);
}

fn draw_account_config(f: &mut Frame, app: &App, area: Rect) {
    let mask = |s: &str| -> String {
        if app.show_passwords {
            s.to_string()
        } else {
            "•".repeat(s.chars().count())
        }
    };

    let ssh_label = match &app.ssh_pubkey_path {
        Some(p) => format!(
            "[{}] Include local SSH public key ({})",
            if app.include_ssh_key { "x" } else { " " },
            p.display()
        ),
        None => "[ ] No local SSH public key found (password SSH enabled)".to_string(),
    };

    let rows: Vec<(AccountField, &str, String)> = vec![
        (AccountField::Username, "SSH Username       ", app.username.clone()),
        (AccountField::Password, "SSH Password       ", mask(&app.password)),
        (
            AccountField::ConfirmPassword,
            "Confirm Password   ",
            mask(&app.confirm_password),
        ),
        (
            AccountField::Hostname,
            "Hostname (.local)  ",
            app.hostname.clone(),
        ),
        (
            AccountField::WifiCountry,
            "Wi-Fi Country (ISO)",
            app.wifi_country.clone(),
        ),
        (
            AccountField::Timezone,
            "Timezone           ",
            app.timezone.clone(),
        ),
        (AccountField::IncludeSshKey, "SSH Public Key     ", ssh_label),
    ];

    let mut lines = vec![Line::from("")];
    for (field, label, val) in rows {
        let focused = app.account_field == field;
        let marker = if focused { "▶ " } else { "  " };
        let label_style = if focused {
            Style::default()
                .fg(Color::Yellow)
                .add_modifier(Modifier::BOLD)
        } else {
            Style::default().fg(Color::Cyan)
        };
        let val_style = if focused {
            Style::default()
                .fg(Color::White)
                .bg(Color::DarkGray)
                .add_modifier(Modifier::BOLD)
        } else {
            Style::default().fg(Color::White)
        };
        let cursor = if focused && field != AccountField::IncludeSshKey {
            "_"
        } else {
            ""
        };
        lines.push(Line::from(vec![
            Span::styled(marker, label_style),
            Span::styled(format!("{}: ", label), label_style),
            Span::styled(format!(" {}{} ", val, cursor), val_style),
        ]));
        lines.push(Line::from(""));
    }

    lines.push(Line::from(Span::styled(
        format!(
            "  You will connect via: ssh {}@{}.local",
            if app.username.is_empty() { "<user>" } else { &app.username },
            if app.hostname.is_empty() { "<host>" } else { &app.hostname }
        ),
        Style::default().fg(Color::Green),
    )));

    let form = Paragraph::new(lines).block(
        Block::default()
            .title(" Step 3: Username, Password & Hostname (Tab/↑/↓ move, F2 toggle password) ")
            .borders(Borders::ALL),
    );
    f.render_widget(form, area);
}

fn draw_wifi_config(f: &mut Frame, app: &App, area: Rect) {
    let parts = Layout::default()
        .direction(Direction::Vertical)
        .constraints([Constraint::Min(8), Constraint::Length(4)])
        .split(area);

    let title = " Step 4: Wi-Fi Networks (a: Add, e: Edit, d: Delete, i: Import Saved, F2: Show Pass) ";

    if app.wifi_networks.is_empty() {
        let empty = Paragraph::new(vec![
            Line::from(""),
            Line::from(Span::styled(
                "No Wi-Fi networks added yet.",
                Style::default().fg(Color::Yellow).add_modifier(Modifier::BOLD),
            )),
            Line::from(""),
            Line::from("Press 'a' to add a Wi-Fi SSID & password, or 'i' to import saved Wi-Fi networks."),
            Line::from("Press Enter to continue (Ethernet DHCP will still be enabled)."),
        ])
        .alignment(Alignment::Center)
        .block(Block::default().title(title).borders(Borders::ALL));
        f.render_widget(empty, parts[0]);
    } else {
        let items: Vec<ListItem> = app
            .wifi_networks
            .iter()
            .enumerate()
            .map(|(idx, net)| {
                let pw_disp = if net.password.is_empty() {
                    "(open / no password)".to_string()
                } else if app.show_passwords {
                    net.password.clone()
                } else {
                    "•".repeat(net.password.chars().count())
                };
                ListItem::new(Line::from(vec![
                    Span::styled(
                        format!("{:>2}. ", idx + 1),
                        Style::default().fg(Color::DarkGray),
                    ),
                    Span::styled(
                        format!("{:<30}", net.ssid),
                        Style::default()
                            .fg(Color::Cyan)
                            .add_modifier(Modifier::BOLD),
                    ),
                    Span::styled(format!("  Pass: {}", pw_disp), Style::default().fg(Color::Gray)),
                ]))
            })
            .collect();

        let mut state = ListState::default();
        state.select(Some(app.selected_wifi));

        let list = List::new(items)
            .block(Block::default().title(title).borders(Borders::ALL))
            .highlight_style(
                Style::default()
                    .bg(Color::DarkGray)
                    .add_modifier(Modifier::BOLD),
            )
            .highlight_symbol("▶ ");
        f.render_stateful_widget(list, parts[0], &mut state);
    }

    let eth_note = Paragraph::new(vec![
        Line::from(vec![
            Span::styled("Ethernet (eth0): ", Style::default().fg(Color::Green).add_modifier(Modifier::BOLD)),
            Span::raw("DHCP enabled automatically for direct RJ45 cable / LAN fallback."),
        ]),
        Line::from(vec![
            Span::styled("Regulatory Domain: ", Style::default().fg(Color::Cyan)),
            Span::raw(format!("{} (unblocks Wi-Fi rfkill automatically on first boot)", app.wifi_country)),
        ]),
    ])
    .block(Block::default().title(" Network Summary ").borders(Borders::ALL));
    f.render_widget(eth_note, parts[1]);
}

fn draw_wifi_modal(f: &mut Frame, app: &App, modal: &crate::app::WifiModal) {
    let area = centered_rect(64, 11, f.area());
    f.render_widget(Clear, area);

    let title = if modal.editing_index.is_some() {
        " Edit Wi-Fi Network "
    } else {
        " Add Wi-Fi Network "
    };

    let pw_display = if app.show_passwords {
        modal.password.clone()
    } else {
        "•".repeat(modal.password.chars().count())
    };

    let ssid_style = if !modal.focus_password {
        Style::default().fg(Color::White).bg(Color::DarkGray).add_modifier(Modifier::BOLD)
    } else {
        Style::default().fg(Color::White)
    };
    let pw_style = if modal.focus_password {
        Style::default().fg(Color::White).bg(Color::DarkGray).add_modifier(Modifier::BOLD)
    } else {
        Style::default().fg(Color::White)
    };

    let lines = vec![
        Line::from(""),
        Line::from(vec![
            Span::styled(
                if !modal.focus_password { "▶ SSID     : " } else { "  SSID     : " },
                Style::default().fg(Color::Cyan),
            ),
            Span::styled(
                format!(" {}{} ", modal.ssid, if !modal.focus_password { "_" } else { "" }),
                ssid_style,
            ),
        ]),
        Line::from(""),
        Line::from(vec![
            Span::styled(
                if modal.focus_password { "▶ Password : " } else { "  Password : " },
                Style::default().fg(Color::Cyan),
            ),
            Span::styled(
                format!(" {}{} ", pw_display, if modal.focus_password { "_" } else { "" }),
                pw_style,
            ),
        ]),
        Line::from(""),
        Line::from(Span::styled(
            "  Tab: switch field  •  F2: show/hide password  •  Enter: Save  •  Esc: Cancel",
            Style::default().fg(Color::DarkGray),
        )),
    ];

    let widget = Paragraph::new(lines).block(
        Block::default()
            .title(title)
            .borders(Borders::ALL)
            .border_style(Style::default().fg(Color::Yellow)),
    );
    f.render_widget(widget, area);
}

fn draw_confirm_flash(f: &mut Frame, app: &App, area: Rect) {
    let img_desc = app
        .current_image()
        .map(|i| format!("{} ({})", i.file_name, i.detected_os))
        .unwrap_or_else(|| "None".into());
    let drv_desc = app
        .current_drive()
        .map(|d| format!("{} — {} ({}, {})", d.device_path, d.model, format_bytes(d.size_bytes), d.bus_info))
        .unwrap_or_else(|| "None".into());
    let wifi_list = if app.wifi_networks.is_empty() {
        "None (Ethernet DHCP only)".to_string()
    } else {
        app.wifi_networks
            .iter()
            .map(|w| w.ssid.as_str())
            .collect::<Vec<_>>()
            .join(", ")
    };

    let lines = vec![
        Line::from(""),
        Line::from(vec![
            Span::styled("  OS Image      : ", Style::default().fg(Color::Cyan)),
            Span::styled(img_desc, Style::default().add_modifier(Modifier::BOLD)),
        ]),
        Line::from(vec![
            Span::styled("  Target Drive  : ", Style::default().fg(Color::Cyan)),
            Span::styled(drv_desc, Style::default().fg(Color::Yellow).add_modifier(Modifier::BOLD)),
        ]),
        Line::from(vec![
            Span::styled("  SSH Login     : ", Style::default().fg(Color::Cyan)),
            Span::raw(format!("ssh {}@{}.local", app.username, app.hostname)),
        ]),
        Line::from(vec![
            Span::styled("  SSH Key       : ", Style::default().fg(Color::Cyan)),
            Span::raw(if app.include_ssh_key {
                "Included + password login enabled"
            } else {
                "Password login enabled"
            }),
        ]),
        Line::from(vec![
            Span::styled("  Locale        : ", Style::default().fg(Color::Cyan)),
            Span::raw(format!("Wi-Fi Country: {}  |  Timezone: {}", app.wifi_country, app.timezone)),
        ]),
        Line::from(vec![
            Span::styled("  Wi-Fi SSIDs   : ", Style::default().fg(Color::Cyan)),
            Span::raw(wifi_list),
        ]),
        Line::from(vec![
            Span::styled("  Ethernet      : ", Style::default().fg(Color::Cyan)),
            Span::raw("eth0 DHCP enabled (RJ45 fallback ready)"),
        ]),
        Line::from(""),
        Line::from(Span::styled(
            "  ⚠ WARNING: ALL DATA ON THE TARGET DRIVE WILL BE PERMANENTLY ERASED!",
            Style::default().fg(Color::Red).add_modifier(Modifier::BOLD),
        )),
        Line::from(""),
        Line::from(vec![
            Span::styled("  Type YES and press Enter to Flash [Done]: ", Style::default().fg(Color::Yellow).add_modifier(Modifier::BOLD)),
            Span::styled(
                format!(" {}_ ", app.confirm_input),
                Style::default().fg(Color::White).bg(Color::DarkGray).add_modifier(Modifier::BOLD),
            ),
        ]),
    ];

    let panel = Paragraph::new(lines)
        .wrap(Wrap { trim: false })
        .block(
            Block::default()
                .title(" Step 5: Review & Confirm Flash ")
                .borders(Borders::ALL)
                .border_style(Style::default().fg(Color::Yellow)),
        );
    f.render_widget(panel, area);
}

fn draw_flashing(f: &mut Frame, app: &App, area: Rect) {
    let parts = Layout::default()
        .direction(Direction::Vertical)
        .constraints([
            Constraint::Length(5),
            Constraint::Min(8),
            Constraint::Length(4),
        ])
        .split(area);

    let ratio = if app.flash_total_bytes > 0 {
        (app.flash_bytes_written as f64 / app.flash_total_bytes as f64).clamp(0.0, 1.0)
    } else if app.flash_state == FlashState::Done {
        1.0
    } else {
        0.0
    };

    let gauge_color = match app.flash_state {
        FlashState::Running => Color::Cyan,
        FlashState::Done => Color::Green,
        FlashState::Failed => Color::Red,
    };

    let label = format!(
        "{:.1}%  ({} / {}  •  {:.1} MiB/s)",
        ratio * 100.0,
        format_bytes(app.flash_bytes_written),
        format_bytes(app.flash_total_bytes),
        app.flash_mb_per_sec
    );

    let gauge = Gauge::default()
        .block(
            Block::default()
                .title(format!(" {} ", app.flash_stage))
                .borders(Borders::ALL),
        )
        .gauge_style(Style::default().fg(gauge_color).add_modifier(Modifier::BOLD))
        .ratio(ratio)
        .label(label);
    f.render_widget(gauge, parts[0]);

    let log_items: Vec<ListItem> = app
        .flash_logs
        .iter()
        .rev()
        .take(50)
        .rev()
        .map(|l| {
            let style = if l.starts_with("ERROR:") {
                Style::default().fg(Color::Red).add_modifier(Modifier::BOLD)
            } else {
                Style::default().fg(Color::White)
            };
            ListItem::new(Line::from(Span::styled(l.as_str(), style)))
        })
        .collect();
    let logs = List::new(log_items).block(
        Block::default()
            .title(" Live Flash & Configuration Log ")
            .borders(Borders::ALL),
    );
    f.render_widget(logs, parts[1]);

    let summary = match app.flash_state {
        FlashState::Running => Paragraph::new(
            "Do NOT unplug the microSD card reader until flushing finishes.",
        )
        .style(Style::default().fg(Color::Yellow))
        .alignment(Alignment::Center),
        FlashState::Done => Paragraph::new(vec![
            Line::from(Span::styled(
                "DONE! Safe to unplug the microSD card, insert it into Raspberry Pi 4, and power on.",
                Style::default().fg(Color::Green).add_modifier(Modifier::BOLD),
            )),
            Line::from(format!(
                "Wait ~60-90s on first boot, then connect:  ssh {}@{}.local   (Press Enter or q to exit)",
                app.username, app.hostname
            )),
        ])
        .alignment(Alignment::Center),
        FlashState::Failed => Paragraph::new(
            "Flashing stopped with an error. Check the log above and press q or Enter to exit.",
        )
        .style(Style::default().fg(Color::Red).add_modifier(Modifier::BOLD))
        .alignment(Alignment::Center),
    };
    f.render_widget(
        summary.block(Block::default().borders(Borders::ALL)),
        parts[2],
    );
}

fn draw_footer(f: &mut Frame, app: &App, area: Rect) {
    let content = if let Some((msg, is_err)) = &app.status_msg {
        let style = if *is_err {
            Style::default().fg(Color::Red).add_modifier(Modifier::BOLD)
        } else {
            Style::default().fg(Color::Green)
        };
        Line::from(Span::styled(format!(" {}", msg), style))
    } else {
        let hint = match app.step {
            Step::SelectImage => " ↑/↓ Select Image  •  Enter Next  •  r Rescan images/  •  q Quit",
            Step::SelectDrive => " ↑/↓ Select Drive  •  Enter Next  •  r Refresh  •  Esc Back  •  q Quit",
            Step::AccountConfig => " Tab/↑/↓ Switch Field  •  Space Toggle SSH Key  •  F2 Show Pass  •  Enter Next  •  Esc Back",
            Step::WifiConfig => " a Add Wi-Fi  •  e Edit  •  d Delete  •  i Import Saved  •  Enter Review & Done  •  Esc Back",
            Step::ConfirmFlash => " Type YES + Enter to Flash  •  Esc Back",
            Step::Flashing => " Flashing in progress... (Press q / Enter when finished)",
        };
        Line::from(Span::styled(hint, Style::default().fg(Color::Gray)))
    };

    let footer = Paragraph::new(content).block(Block::default().borders(Borders::ALL));
    f.render_widget(footer, area);
}

fn centered_rect(percent_x: u16, height: u16, area: Rect) -> Rect {
    let v = Layout::default()
        .direction(Direction::Vertical)
        .constraints([
            Constraint::Min(0),
            Constraint::Length(height.min(area.height)),
            Constraint::Min(0),
        ])
        .split(area);
    let h = Layout::default()
        .direction(Direction::Horizontal)
        .constraints([
            Constraint::Percentage((100 - percent_x) / 2),
            Constraint::Percentage(percent_x),
            Constraint::Percentage((100 - percent_x) / 2),
        ])
        .split(v[1]);
    h[1]
}
