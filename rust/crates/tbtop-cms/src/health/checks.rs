//! The built-in checks. Config-based ones answer Ok with nothing to check outside a running
//! application (tests on a bare store).

use std::collections::HashMap;
use std::sync::Arc;

use laravel::config::Config;
use serde_json::Value;
use tbtop_admin::dsl::S;

use super::{CheckResult, HealthCheck, HealthStatus};
use crate::BoxFuture;
use crate::forms::{self, BLOCKS_KIND};
use crate::site::{Site, SiteError};
use crate::store::{SharedBlockRow, shared_ref};
use crate::submissions::notify::{chat_ids, is_email, list_setting};

type CheckFn = for<'a> fn(&'a Site) -> BoxFuture<'a, Result<CheckResult, SiteError>>;

/// A built-in check: its id and an async fn.
struct Check(&'static str, CheckFn);

impl HealthCheck for Check {
    fn id(&self) -> &str {
        self.0
    }

    fn run<'a>(&'a self, site: &'a Site) -> BoxFuture<'a, Result<CheckResult, SiteError>> {
        (self.1)(site)
    }
}

/// The built-in checks, in report order.
pub fn defaults() -> Vec<Box<dyn HealthCheck>> {
    let checks: [(&'static str, CheckFn); 10] = [
        ("robots_txt", |site| Box::pin(static_file(site, "robots_txt", "robots.txt", HealthStatus::Error))),
        ("llms_txt", |site| Box::pin(static_file(site, "llms_txt", "llms.txt", HealthStatus::Warning))),
        ("app_url", |_| Box::pin(async { Ok(app_url()) })),
        ("session_driver", |_| Box::pin(async { Ok(session_driver()) })),
        ("default_language", |site| Box::pin(default_language(site))),
        ("notifications_configured", |site| Box::pin(notifications(site))),
        ("unregistered_block_rows", |site| {
            Box::pin(block_rows(site, "unregistered_block_rows", Problem::Unregistered))
        }),
        ("broken_shared_references", |site| Box::pin(block_rows(site, "broken_shared_references", Problem::Shared))),
        ("page_types", |site| Box::pin(page_types(site))),
        ("orphaned_shell_blocks", |site| Box::pin(orphaned_shell_blocks(site))),
    ];
    checks.into_iter().map(|(id, run)| Box::new(Check(id, run)) as Box<dyn HealthCheck>).collect()
}

/// The running app's config; `None` on a bare store (tests).
fn app_config() -> Option<Arc<Config>> {
    // laravel-rust 0.1 has no fallible accessor: `config()` panics outside the app.
    laravel::context::Context::current()?;
    std::panic::catch_unwind(laravel::config).ok()
}

/// A file under `public/` is served before any route, so it hides the dynamic one.
async fn static_file(_: &Site, id: &str, file: &str, status: HealthStatus) -> Result<CheckResult, SiteError> {
    let present = app_config().is_some_and(|config| config.app.public_path(file).exists());
    Ok(match present {
        true => CheckResult::new(id, status, "present").hint("hints.present"),
        false => CheckResult::ok(id),
    })
}

fn app_url() -> CheckResult {
    const ID: &str = "app_url";
    let Some(config) = app_config() else { return CheckResult::ok(ID).with("url", "") };
    if !config.app.env.is_production() {
        return CheckResult::new(ID, HealthStatus::Ok, "not_production").with("environment", config.app.env.as_str());
    }
    let url = config.app.url.clone();
    let (scheme, rest) = url.split_once("://").unwrap_or(("", ""));
    let host = rest.split(['/', '?', '#']).next().unwrap_or_default().split(':').next().unwrap_or_default();
    if !matches!(scheme, "http" | "https") || host.is_empty() {
        let shown = if url.is_empty() { "(empty)".to_string() } else { url };
        return CheckResult::new(ID, HealthStatus::Error, "malformed").with("url", shown).hint("hints.malformed");
    }
    if host.contains("localhost") || host == "127.0.0.1" || scheme == "http" {
        return CheckResult::new(ID, HealthStatus::Warning, "suspicious").with("url", url).hint("hints.suspicious");
    }
    CheckResult::ok(ID).with("url", url)
}

fn session_driver() -> CheckResult {
    use laravel::config::session::Driver;
    const ID: &str = "session_driver";
    let Some(config) = app_config() else { return CheckResult::ok(ID).with("driver", "") };
    // A cookie session caps at ~4KB, a memory one dies with the request: PHP's `array`.
    let problem = match &config.session.driver {
        Driver::Cookie => Some("cookie"),
        Driver::Memory => Some("array"),
        _ => None,
    };
    match problem {
        Some(kind) => CheckResult::new(ID, HealthStatus::Warning, kind).hint(&format!("hints.{kind}")),
        None => CheckResult::ok(ID).with("driver", format!("{:?}", config.session.driver).to_lowercase()),
    }
}

async fn default_language(site: &Site) -> Result<CheckResult, SiteError> {
    const ID: &str = "default_language";
    let languages = site.store.languages().await?;
    Ok(match languages.iter().find(|l| l.is_default && l.is_frontend_active) {
        Some(language) => CheckResult::ok(ID).with("locale", language.locale.clone()),
        None => CheckResult::new(ID, HealthStatus::Error, "missing").hint("hints.missing"),
    })
}

/// An enabled `form.submission` channel without what it needs to send.
async fn notifications(site: &Site) -> Result<CheckResult, SiteError> {
    const ID: &str = "notifications_configured";
    let enabled = site.enabled_channels("form.submission").await?;
    let settings = site.settings_map().await?;
    let filled = |key: &str| settings.get(key).and_then(Value::as_str).is_some_and(|v| !v.trim().is_empty());
    let mut problems = Vec::new();
    if enabled.iter().any(|c| c == "mail") {
        let recipients = list_setting(settings.get("notifications.mail.recipients"));
        if !recipients.iter().any(|r| is_email(r)) {
            problems.push("hints.mail_no_recipients");
        }
        let app_from = app_config().is_some_and(|c| !c.mail.from.email().trim().is_empty());
        if !filled("mail.from_address") && !app_from {
            problems.push("hints.mail_no_from");
        }
    }
    if enabled.iter().any(|c| c == "telegram") {
        if !filled("notifications.telegram.bot_token") {
            problems.push("hints.telegram_no_token");
        }
        if chat_ids(settings.get("notifications.telegram.chat_ids")).is_empty() {
            problems.push("hints.telegram_no_chat_ids");
        }
    }
    if problems.is_empty() {
        return Ok(CheckResult::ok(ID));
    }
    Ok(CheckResult::new(ID, HealthStatus::Warning, "warning").hint_lines(&problems))
}

#[derive(Clone, Copy, PartialEq, Eq)]
enum Problem {
    Unregistered,
    /// A reference to a missing shared block or one of another kind.
    Shared,
}

/// PHP `BlockRowProblem::of`.
fn problem_of(row: &Value, site: &Site, shared: &HashMap<i64, SharedBlockRow>) -> Option<Problem> {
    let kind = row.get("kind").and_then(Value::as_str).unwrap_or_default();
    if !site.registries.blocks.has(kind) {
        return Some(Problem::Unregistered);
    }
    let reference = shared_ref(row)?;
    match shared.get(&reference) {
        Some(block) if block.kind == kind => None,
        _ => Some(Problem::Shared),
    }
}

/// Rows with `problem`, counted per container: `page #3: 2`, `layout promo.banner: 1`.
async fn block_rows(site: &Site, id: &str, problem: Problem) -> Result<CheckResult, SiteError> {
    let shared: HashMap<i64, SharedBlockRow> =
        site.store.shared_blocks().await?.into_iter().map(|b| (b.id, b)).collect();
    let count = |content: Option<&Value>| {
        content
            .and_then(Value::as_array)
            .into_iter()
            .flatten()
            .filter(|row| problem_of(row, site, &shared) == Some(problem))
            .count()
    };
    let mut lines = Vec::new();
    for page in site.store.page_scan().await? {
        match count(page.content.as_ref()) {
            0 => {}
            n => lines.push(format!("page #{}: {n}", page.id)),
        }
    }
    let mut layouts = site.store.layouts().await?;
    layouts.sort_by(|a, b| a.slot.cmp(&b.slot));
    for layout in layouts {
        match count(layout.content.as_ref()) {
            0 => {}
            n => lines.push(format!("layout {}: {n}", layout.slot)),
        }
    }
    Ok(match lines.is_empty() {
        true => CheckResult::ok(id),
        false => CheckResult::new(id, HealthStatus::Warning, "warning")
            .with("containers", lines.join("; "))
            .hint("hints.warning"),
    })
}

/// Pages whose type is not registered: `type=old: 3 (#4, #7, #9)`.
async fn page_types(site: &Site) -> Result<CheckResult, SiteError> {
    const ID: &str = "page_types";
    const SAMPLE: usize = 5;
    let mut by_type: Vec<(String, Vec<i64>)> = Vec::new();
    for page in site.store.page_scan().await? {
        if site.registries.page_types.has(&page.page_type) {
            continue;
        }
        match by_type.iter_mut().find(|(t, _)| *t == page.page_type) {
            Some((_, ids)) => ids.push(page.id),
            None => by_type.push((page.page_type, vec![page.id])),
        }
    }
    if by_type.is_empty() {
        return Ok(CheckResult::ok(ID));
    }
    by_type.sort();
    let lines: Vec<String> = by_type
        .iter()
        .map(|(page_type, ids)| {
            let sample: Vec<String> = ids.iter().take(SAMPLE).map(|id| format!("#{id}")).collect();
            let more = if ids.len() > SAMPLE { ", …" } else { "" };
            format!("type={page_type}: {} ({}{more})", ids.len(), sample.join(", "))
        })
        .collect();
    Ok(CheckResult::new(ID, HealthStatus::Warning, "warning").with("pairs", lines.join("; ")).hint("hints.warning"))
}

/// Stored `shell.{field}` block lists the Shell no longer declares.
async fn orphaned_shell_blocks(site: &Site) -> Result<CheckResult, SiteError> {
    const ID: &str = "orphaned_shell_blocks";
    let declared: Vec<String> = site
        .registries
        .layouts
        .get("shell")
        .map(|shell| {
            shell.fields(&S::new()).iter().map(forms::info).filter(|f| f.kind == BLOCKS_KIND).map(|f| f.name).collect()
        })
        .unwrap_or_default();
    let mut orphaned: Vec<String> = site
        .store
        .layouts()
        .await?
        .into_iter()
        .filter(|row| row.content.as_ref().and_then(Value::as_array).is_some_and(|rows| !rows.is_empty()))
        .filter_map(|row| row.slot.strip_prefix("shell.").map(str::to_string))
        .filter(|field| !declared.contains(field))
        .collect();
    orphaned.sort();
    Ok(match orphaned.is_empty() {
        true => CheckResult::ok(ID),
        false => CheckResult::new(ID, HealthStatus::Warning, "warning")
            .with("fields", orphaned.join(", "))
            .hint("hints.warning"),
    })
}
