//! Site health on a bare store: the content checks find their rows, a broken check becomes
//! an Error without hiding the others, results render in the reader's locale; the
//! translator's fallback, placeholders and plural forms.

use std::sync::Arc;

use pretty_assertions::assert_eq;
use serde_json::json;
use tbtop_cms::health::{CheckResult, HealthCheck, HealthStatus};
use tbtop_cms::lang;
use tbtop_cms::prelude::*;
use tbtop_cms::registry::Registries;
use tbtop_cms::site::SiteError;
use tbtop_cms::store::{LanguageRow, LayoutRow, MemoryStore, PageRow, SharedBlockRow};
use tbtop_cms::{BoxFuture, Site, SiteConfig};

struct Note;

impl Block for Note {
    fn form(&self, s: &S) -> Vec<FieldBuilder> {
        fields![s.text("text")]
    }
}

fn site(store: MemoryStore) -> Site {
    let registries = Registries::default();
    registries.blocks.register("note", Note).unwrap();
    Site { registries: Arc::new(registries), store: Arc::new(store), config: SiteConfig::default() }
}

fn language(locale: &str, default: bool, active: bool) -> LanguageRow {
    LanguageRow {
        name: locale.into(),
        locale: locale.into(),
        is_default: default,
        og_locale: None,
        is_admin_active: true,
        is_frontend_active: active,
    }
}

fn status_of<'a>(report: &'a tbtop_cms::health::HealthReport, check: &str) -> &'a CheckResult {
    report.results.iter().find(|r| r.check == check).unwrap_or_else(|| panic!("no {check} result"))
}

#[tokio::test]
async fn a_clean_site_passes_every_check() {
    let site = site(MemoryStore { languages: vec![language("en", true, true)].into(), ..MemoryStore::default() });
    let report = site.health(&[]).await;
    let bad: Vec<_> = report.results.iter().filter(|r| r.status != HealthStatus::Ok).map(|r| r.check.clone()).collect();
    assert_eq!(bad, Vec::<String>::new());
    assert_eq!(report.exit_code(), 0);
}

#[tokio::test]
async fn content_problems_are_counted_per_container() {
    let store = MemoryStore {
        languages: vec![language("en", false, true)].into(),
        pages: vec![
            PageRow {
                id: 3,
                page_type: "article".into(),
                content: Some(json!([
                    { "id": "a", "kind": "gone" },
                    { "id": "b", "kind": "note", "shared": 9 },
                    { "id": "c", "kind": "note", "shared": 1 },
                ])),
                ..PageRow::default()
            },
            PageRow { id: 4, page_type: "old".into(), ..PageRow::default() },
            PageRow { id: 5, page_type: "old".into(), ..PageRow::default() },
        ]
        .into(),
        layouts: vec![LayoutRow {
            slot: "shell.banner".into(),
            content: Some(json!([{ "id": "s", "kind": "gone" }])),
            ..LayoutRow::default()
        }]
        .into(),
        shared_blocks: vec![SharedBlockRow { id: 1, kind: "other".into(), ..SharedBlockRow::default() }].into(),
        ..MemoryStore::default()
    };
    let report = site(store).health(&[]).await;
    let en = |check: &str| status_of(&report, check).message("en");

    assert_eq!(
        en("unregistered_block_rows"),
        "Rows whose block kind is no longer registered, per container: page #3: 1; layout shell.banner: 1."
    );
    assert_eq!(
        en("broken_shared_references"),
        "Rows that point at a missing shared block, or one of another kind, per container: page #3: 2."
    );
    assert_eq!(en("page_types"), "Pages whose type is not registered: type=old: 2 (#4, #5).");
    assert_eq!(en("orphaned_shell_blocks"), "These shell block lists hold blocks the Shell no longer renders: banner.");
    let language = status_of(&report, "default_language");
    assert_eq!(language.status, HealthStatus::Error);
    assert_eq!(language.label("uk"), "Мова за замовчуванням");
    assert_eq!(report.exit_code(), 1);
}

#[tokio::test]
async fn an_enabled_channel_without_settings_warns() {
    let settings = vec![
        ("notifications.form.submission.channels".to_string(), Some(json!(["mail", "telegram"]).to_string())),
        ("notifications.telegram.chat_ids".to_string(), Some(json!("123 # Dima").to_string())),
    ];
    let store = MemoryStore {
        languages: vec![language("en", true, true)].into(),
        settings: settings.into(),
        ..MemoryStore::default()
    };
    let report = site(store).health(&[]).await;
    let result = status_of(&report, "notifications_configured");
    assert_eq!(result.status, HealthStatus::Warning);
    let hint = result.hint_text("en").unwrap();
    assert!(hint.contains("no recipients are set"), "{hint}");
    assert!(hint.contains("no bot token is set"), "{hint}");
    assert!(!hint.contains("chat"), "chat ids are set: {hint}");
}

struct Broken;

impl HealthCheck for Broken {
    fn id(&self) -> &str {
        "broken"
    }

    fn run<'a>(&'a self, _: &'a Site) -> BoxFuture<'a, Result<CheckResult, SiteError>> {
        Box::pin(async { panic!("boom") })
    }
}

#[tokio::test]
async fn a_panicking_check_is_an_error_and_the_others_still_run() {
    let site = site(MemoryStore { languages: vec![language("en", true, true)].into(), ..MemoryStore::default() });
    let report = site.health(&[Box::new(Broken)]).await;
    let broken = status_of(&report, "broken");
    assert_eq!(broken.status, HealthStatus::Error);
    assert_eq!(broken.message("en"), "The check crashed unexpectedly: boom");
    assert_eq!(report.count(HealthStatus::Ok), report.results.len() - 1);
}

#[test]
fn the_translator_falls_back_fills_and_picks_plural_forms() {
    assert_eq!(lang::t("uk", "health.statuses.warning"), "Попередження");
    assert_eq!(lang::t("de", "health.statuses.warning"), "Warning", "an unknown locale falls back to en");
    assert_eq!(lang::t("en", "no.such.key"), "no.such.key");
    assert_eq!(
        lang::t_with("en", "health.console.summary", &[("ok", "3"), ("warnings", "1"), ("errors", "0")]),
        "3 ok, 1 warning(s), 0 error(s)."
    );
    let blocks = |locale: &str, n: i64| lang::choice(locale, "layout.blocks_count", n, &[]);
    assert_eq!([blocks("en", 1), blocks("en", 5)], ["1 block", "5 blocks"]);
    assert_eq!(
        [blocks("uk", 1), blocks("uk", 3), blocks("uk", 5), blocks("uk", 21), blocks("uk", 12)],
        ["1 блок", "3 блоки", "5 блоків", "21 блок", "12 блоків"]
    );
}
