//! Shared blocks: a row `"shared": id` resolves from the shared block, a missing one or one
//! of another kind is skipped, placements are found in pages and layouts.

use std::sync::Arc;

use pretty_assertions::assert_eq;
use serde_json::{Value, json};
use tbtop_cms::blocks::resolve_list;
use tbtop_cms::locale::Locales;
use tbtop_cms::prelude::*;
use tbtop_cms::registry::Registries;
use tbtop_cms::store::{LayoutRow, MemoryStore, PageRow, SharedBlockRow, SharedPlacement};
use tbtop_cms::{Site, SiteConfig};

struct Note;

impl Block for Note {
    fn form(&self, s: &S) -> Vec<FieldBuilder> {
        fields![s.text("text").translatable()]
    }
}

struct Other;

impl Block for Other {
    fn form(&self, s: &S) -> Vec<FieldBuilder> {
        fields![s.text("text")]
    }
}

fn site() -> Site {
    let shared = |id: i64, kind: &str, text: Value| SharedBlockRow {
        id,
        name: format!("Shared {id}"),
        kind: kind.into(),
        data: json!({ "text": text }).as_object().unwrap().clone(),
        ..SharedBlockRow::default()
    };
    let store = MemoryStore {
        shared_blocks: vec![
            shared(1, "note", json!({ "en": "Hello", "uk": "Привіт" })),
            shared(2, "other", json!("x")),
        ]
        .into(),
        pages: vec![
            PageRow {
                id: 10,
                content: Some(json!([{ "id": "a", "kind": "note", "shared": 1 }])),
                ..PageRow::default()
            },
            PageRow {
                id: 11,
                content: Some(
                    json!([{ "id": "b", "kind": "note", "shared": "1" }, { "id": "c", "kind": "note", "shared": 1 }]),
                ),
                ..PageRow::default()
            },
        ]
        .into(),
        layouts: vec![LayoutRow {
            slot: "footer".into(),
            content: Some(json!([{ "id": "f", "kind": "other", "shared": 2 }])),
            ..LayoutRow::default()
        }]
        .into(),
        ..MemoryStore::default()
    };
    let registries = Registries::default();
    registries.blocks.register("note", Note).unwrap();
    registries.blocks.register("other", Other).unwrap();
    Site {
        registries: Arc::new(registries),
        store: Arc::new(store),
        config: SiteConfig { debug: Some(false), ..SiteConfig::default() },
    }
}

fn ctx(site: &Site, locale: &str) -> ResolveContext {
    let locales = Locales { locale: locale.into(), fallback: "en".into(), all: vec!["en".into(), "uk".into()] };
    ResolveContext::new(site, locales, None, 0)
}

#[tokio::test]
async fn a_reference_resolves_from_the_shared_block_in_the_locale() {
    let site = site();
    let content = [
        json!({ "id": "a", "kind": "note", "shared": 1, "data": { "text": { "en": "ignored" } } }),
        json!({ "id": "b", "kind": "note", "shared": "1", "sort": 5 }),
        json!({ "id": "c", "kind": "note", "shared": 99 }),
        json!({ "id": "d", "kind": "note", "shared": 2 }),
        json!({ "id": "e", "kind": "note", "shared": "x", "data": { "text": { "en": "inline" } } }),
    ];
    let uk = resolve_list(&content, &ctx(&site, "uk")).await;
    let got: Vec<(&str, &Value)> = uk.iter().map(|b| (b.id.as_str(), &b.props["text"])).collect();
    assert_eq!(got, [("a", &json!("Привіт")), ("e", &json!("inline")), ("b", &json!("Привіт"))]);
}

#[tokio::test]
async fn placements_are_found_in_pages_and_layouts() {
    let site = site();
    let placements = site.store.shared_placements().await.unwrap();
    assert_eq!(
        placements,
        [
            SharedPlacement::Page { id: 10, name: None, shared: 1 },
            SharedPlacement::Page { id: 11, name: None, shared: 1 },
            SharedPlacement::Layout { slot: "footer".into(), shared: 2 },
        ],
        "a page placing it twice counts once"
    );
}

#[tokio::test]
async fn a_stale_save_is_refused() {
    let site = site();
    let mut block = site.store.shared_block(1).await.unwrap().unwrap();
    block.name = "Renamed".into();
    assert!(site.store.update_shared_block(&block, 10).await.unwrap());
    assert!(!site.store.update_shared_block(&block, 20).await.unwrap(), "lock_version 0 is behind");
    assert_eq!(site.store.shared_block(1).await.unwrap().unwrap().lock_version, 1);
}
