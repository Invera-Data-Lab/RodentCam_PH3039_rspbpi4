mod app;
mod config;
mod drives;
mod flasher;
mod image;
mod ui;
mod wifi;

use anyhow::Result;
use app::App;
use clap::Parser;
use crossterm::event::{self, Event};
use crossterm::execute;
use crossterm::terminal::{
    disable_raw_mode, enable_raw_mode, EnterAlternateScreen, LeaveAlternateScreen,
};
use ratatui::backend::CrosstermBackend;
use ratatui::Terminal;
use std::io;
use std::path::PathBuf;
use std::time::Duration;

#[derive(Parser, Debug)]
#[command(
    name = "flash_tui",
    version,
    about = "Cross-platform Ratatui TUI to validate, flash, and headlessly configure Raspberry Pi OS images"
)]
struct Cli {
    /// Override the directory scanned for OS images (defaults to auto-detecting ./images)
    #[arg(short, long)]
    images_dir: Option<PathBuf>,

    /// Scan images/ and print Raspberry Pi OS compatibility report without launching the TUI
    #[arg(long)]
    check_images: bool,
}

fn main() -> Result<()> {
    let cli = Cli::parse();

    if cli.check_images {
        let dir = image::find_images_dir(cli.images_dir);
        println!("Images directory: {}", dir.display());
        let entries = image::scan_images(&dir)?;
        if entries.is_empty() {
            println!("No image files found.");
        } else {
            for e in entries {
                let tag = match e.compatibility {
                    image::Compatibility::Compatible => "COMPATIBLE",
                    image::Compatibility::CompatibleWithWarning => "WARNING",
                    image::Compatibility::Incompatible => "INCOMPATIBLE",
                };
                println!(
                    "[{}] {} ({}) -> {} | {}",
                    tag,
                    e.file_name,
                    image::format_bytes(e.compressed_bytes),
                    e.detected_os,
                    e.detail
                );
            }
        }
        return Ok(());
    }

    let mut app = App::new(cli.images_dir);

    enable_raw_mode()?;
    let mut stdout = io::stdout();
    execute!(stdout, EnterAlternateScreen)?;
    let backend = CrosstermBackend::new(stdout);
    let mut terminal = Terminal::new(backend)?;

    let res = run_event_loop(&mut terminal, &mut app);

    disable_raw_mode()?;
    execute!(terminal.backend_mut(), LeaveAlternateScreen)?;
    terminal.show_cursor()?;

    res
}

fn run_event_loop(
    terminal: &mut Terminal<CrosstermBackend<io::Stdout>>,
    app: &mut App,
) -> Result<()> {
    while !app.should_quit {
        app.poll_flash_events();
        terminal.draw(|f| ui::draw(f, app))?;

        if event::poll(Duration::from_millis(100))? {
            if let Event::Key(key) = event::read()? {
                // On Windows, crossterm emits Press and Release events; ignore Release/Repeat
                if key.kind == crossterm::event::KeyEventKind::Press {
                    app.handle_key(key);
                }
            }
        }
    }
    Ok(())
}
