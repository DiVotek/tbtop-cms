//! The install commands. Rust has no `vendor:publish`: the config is the host's
//! `SiteConfig`, so install runs the migrations, seeds and prints the host wiring.

use laravel::console::{Console, command};
use laravel::container::Inject;

use crate::site::Site;

fn now() -> i64 {
    laravel::now().timestamp().as_second()
}

fn failed(error: impl std::fmt::Display) -> laravel::Error {
    laravel::Error::msg(error.to_string())
}

/// Install the CMS: run the migrations, seed the languages and create the home page.
#[command("cms:install")]
pub async fn install(
    /// Do not run database migrations.
    #[arg(long)]
    skip_migrations: bool,
    console: &mut Console,
    cms: Inject<Site>,
) -> laravel::Result<u8> {
    if !skip_migrations && !migrate(console)? {
        console.error("Migration failed. Resolve the issue above and re-run `cms:install`.");
        return Ok(1);
    }
    let installed = cms.install(now()).await.map_err(failed)?;
    for invalid in cms.invalid_system_pages() {
        console.warn(format!("System page {invalid} is not created: its type is not registered."));
    }
    console.info(match (installed.languages.is_empty(), installed.system_pages.is_empty()) {
        (true, true) => "Languages and system pages already exist.".to_string(),
        _ => format!(
            "Seeded languages: {}; created system pages: {}.",
            list(&installed.languages),
            list(&installed.system_pages)
        ),
    });
    next_steps(console);
    Ok(0)
}

fn list(items: &[String]) -> String {
    if items.is_empty() { "none".into() } else { items.join(", ") }
}

/// `migrate --force` in a child process: laravel-rust 0.1 keeps its migrator private and has
/// no way to call another command.
fn migrate(console: &mut Console) -> laravel::Result<bool> {
    let binary = std::env::current_exe().map_err(failed)?;
    console.line("Running the migrations...");
    let status = std::process::Command::new(binary).args(["migrate", "--force"]).status().map_err(failed)?;
    Ok(status.success())
}

/// The host wiring the cms cannot do for itself, as PHP prints it.
fn next_steps(console: &mut Console) {
    console.new_line();
    console.warn("Then wire the host up:");
    for line in [
        "  1. Add the provider: .provider(tbtop_cms::CmsServiceProvider::new(SiteConfig { .. }))",
        "  2. Route the pages last: route.fallback(tbtop_cms::site::show)",
        "  3. Mount the admin: TabletopAdmin::cms(site) in the panel",
        "  4. Delete public/robots.txt if the skeleton shipped one: files under public/ are",
        "     served before any route, so it shadows the dynamic /robots.txt.",
        "",
        "  Then run `cms:doctor`.",
    ] {
        console.line(line);
    }
}

/// Create every declared system page that does not exist yet.
#[command("cms:system-pages")]
pub async fn system_pages(console: &mut Console, cms: Inject<Site>) -> laravel::Result<u8> {
    let invalid = cms.invalid_system_pages();
    if !invalid.is_empty() {
        console.error(format!("Fix these system pages first (type unregistered): {}", invalid.join("; ")));
        return Ok(1);
    }
    let created = cms.sync_system_pages(now()).await.map_err(failed)?;
    console.info(if created.is_empty() {
        "All system pages exist.".to_string()
    } else {
        format!("Created: {}", created.join(", "))
    });
    Ok(0)
}
