//! Collections: the `collection` field's pick modes, drafts left out, the entry form's saves
//! and the registry's key check.

use std::sync::Arc;

use pretty_assertions::assert_eq;
use serde_json::{Value, json};
use tbtop_cms::blocks::resolve_list;
use tbtop_cms::collections::EntryForm;
use tbtop_cms::locale::Locales;
use tbtop_cms::prelude::*;
use tbtop_cms::registry::Registries;
use tbtop_cms::store::{EntryRow, LanguageRow, MemoryStore, PageRow, SlugRow};
use tbtop_cms::{Site, SiteConfig};

#[derive(Default)]
struct Reviews;

impl Collection for Reviews {
    fn label(&self) -> &str {
        "Reviews"
    }

    fn fields(&self, s: &S) -> Vec<FieldBuilder> {
        fields![s.text("author"), s.textarea("quote").translatable(), pages("services")]
    }
}

/// A collection without a `pages` field: "related" is not on offer.
#[derive(Default)]
struct Team;

impl Collection for Team {
    fn label(&self) -> &str {
        "Team"
    }

    fn fields(&self, s: &S) -> Vec<FieldBuilder> {
        fields![s.text("name")]
    }
}

struct Wall;

impl Block for Wall {
    fn form(&self, _s: &S) -> Vec<FieldBuilder> {
        fields![
            collection("reviews", "reviews"),
            collection("two", "reviews").max(2),
            collection("one", "reviews").single(),
            collection("team", "team").modes([PickMode::Related, PickMode::Manual]),
            collection("ghost", "nope"),
        ]
    }
}

fn entry(id: i64, author: &str, status: &str, services: &[i64]) -> EntryRow {
    let data = json!({ "author": author, "quote": { "en": format!("{author} says hi") }, "services": services });
    EntryRow {
        id,
        collection: "reviews".into(),
        data: data.as_object().unwrap().clone(),
        title: author.into(),
        status: status.into(),
        // The editor's order runs against the ids.
        sort_order: 10 - id,
        ..EntryRow::default()
    }
}

fn site() -> Site {
    let pages: Vec<PageRow> = [1, 2]
        .into_iter()
        .map(|id| PageRow {
            id,
            page_type: "page".into(),
            status: "published".into(),
            name: Some(json!({ "en": format!("Service {id}") })),
            ..PageRow::default()
        })
        .collect();
    let slugs: Vec<SlugRow> = pages
        .iter()
        .map(|p| SlugRow { page_id: p.id, locale: "en".into(), path: format!("s{}", p.id), ..SlugRow::default() })
        .collect();
    let mut team = entry(7, "Ann", EntryRow::PUBLISHED, &[]);
    team.collection = "team".into();
    team.data = json!({ "name": "Ann" }).as_object().unwrap().clone();
    let store = MemoryStore {
        languages: vec![LanguageRow {
            name: "English".into(),
            locale: "en".into(),
            og_locale: None,
            is_default: true,
            is_admin_active: true,
            is_frontend_active: true,
        }]
        .into(),
        pages: pages.into(),
        page_slugs: slugs.into(),
        entries: vec![
            entry(1, "Bo", EntryRow::PUBLISHED, &[1]),
            entry(2, "Cy", EntryRow::DRAFT, &[1]),
            entry(3, "Di", EntryRow::PUBLISHED, &[2]),
            entry(4, "Ed", EntryRow::PUBLISHED, &[1, 2]),
            team,
        ]
        .into(),
        ..MemoryStore::default()
    };
    let registries = Registries::default();
    registries.blocks.register("Wall", Wall).unwrap();
    registries.collections.register("reviews", Reviews).unwrap();
    registries.collections.register("team", Team).unwrap();
    let config = SiteConfig { base_url: Some("https://site.test".into()), debug: Some(false), ..SiteConfig::default() };
    Site { registries: Arc::new(registries), store: Arc::new(store), config }
}

fn ctx(site: &Site, page: Option<i64>) -> ResolveContext {
    let locales = Locales { locale: "en".into(), fallback: "en".into(), all: vec!["en".into()] };
    let page = page.map(|id| PageRow { id, ..PageRow::default() });
    ResolveContext::new(site, locales, page, 0)
}

async fn wall(site: &Site, page: Option<i64>, data: Value) -> Value {
    let content = [json!({ "id": "w", "kind": "Wall", "data": data })];
    resolve_list(&content, &ctx(site, page)).await.remove(0).props
}

fn authors(list: &Value) -> Vec<&str> {
    list.as_array().unwrap().iter().map(|e| e["author"].as_str().unwrap()).collect()
}

#[tokio::test]
async fn all_lists_the_published_entries_in_the_editors_order() {
    let site = site();
    let props = wall(&site, None, json!({})).await;

    assert_eq!(authors(&props["reviews"]), ["Ed", "Di", "Bo"], "no mode yet: the first allowed one, all");
    let first = &props["reviews"][0];
    assert_eq!(first["id"], 4);
    assert_eq!(first["quote"], "Ed says hi", "translatable fields in the locale");
    assert_eq!(first["services"][1]["name"], "Service 2", "fields resolve by their kind");
    assert_eq!(authors(&props["two"]), ["Ed", "Di"], "max caps every mode");
    assert_eq!(props["one"]["author"], "Ed", "single gives one entry");
    assert_eq!(props["ghost"], json!([]), "an unknown collection lists nothing");
}

#[tokio::test]
async fn latest_takes_the_newest_by_creation() {
    let site = site();
    let props = wall(&site, None, json!({ "reviews": { "mode": "latest", "limit": "2" } })).await;
    assert_eq!(authors(&props["reviews"]), ["Ed", "Di"]);
}

#[tokio::test]
async fn related_takes_the_entries_tied_to_the_page() {
    let site = site();
    let data = json!({ "reviews": { "mode": "related" }, "one": { "mode": "related" } });

    assert_eq!(authors(&wall(&site, Some(1), data.clone()).await["reviews"]), ["Ed", "Bo"]);
    assert_eq!(authors(&wall(&site, Some(2), data.clone()).await["reviews"]), ["Ed", "Di"]);
    let none = wall(&site, None, data).await;
    assert_eq!((&none["reviews"], &none["one"]), (&json!([]), &Value::Null), "no page, nothing related");
}

#[tokio::test]
async fn manual_keeps_the_picked_order_and_skips_drafts_and_unknown_ids() {
    let site = site();
    let props = wall(&site, None, json!({ "reviews": { "mode": "manual", "ids": ["3", 2, 99, 1, 3] } })).await;
    assert_eq!(authors(&props["reviews"]), ["Di", "Bo"]);
}

#[tokio::test]
async fn related_falls_back_when_the_collection_has_no_pages_field() {
    let site = site();
    let props = wall(&site, Some(1), json!({ "team": { "mode": "related", "ids": [7] } })).await;
    let names: Vec<&str> = props["team"].as_array().unwrap().iter().map(|e| e["name"].as_str().unwrap()).collect();
    assert_eq!(names, ["Ann"], "related is not allowed, so the next declared mode, manual");
}

#[tokio::test]
async fn the_entry_form_creates_last_and_refuses_a_stale_save() {
    let site = site();
    let target = site.registries.collections.get("reviews").unwrap();
    let form = EntryForm { site: &site, key: "reviews", collection: target };
    let posted = json!({ "author": " Fay ", "quote": { "en": "Hi" }, "status": "published", "extra": 1 });

    let id = form.create(posted.as_object().unwrap(), 100).await.unwrap();
    let row = site.store.entry(id).await.unwrap().unwrap();
    assert_eq!((row.title.as_str(), row.status.as_str(), row.sort_order), ("Fay", "published", 10));
    assert_eq!(row.data.get("extra"), None, "only the collection's fields are stored");

    let edit = json!({ "author": "Gus", "status": "draft", "lock_version": 0 });
    assert!(form.update(&row, edit.as_object().unwrap(), 200).await.unwrap());
    let saved = site.store.entry(id).await.unwrap().unwrap();
    assert_eq!((saved.title.as_str(), saved.status.as_str(), saved.lock_version), ("Gus", "draft", 1));
    assert_eq!(saved.data["quote"], json!({ "en": "Hi" }), "a field not posted keeps what is stored");

    assert!(!form.update(&saved, edit.as_object().unwrap(), 300).await.unwrap(), "lock_version 0 is behind");
}

#[test]
fn the_registry_refuses_a_bad_key_or_a_reserved_field() {
    struct Bad;
    impl Collection for Bad {
        fn label(&self) -> &str {
            "Bad"
        }
        fn fields(&self, s: &S) -> Vec<FieldBuilder> {
            fields![s.text("status")]
        }
    }
    let registries = Registries::default();
    assert!(registries.collections.register("Reviews", Team).is_err());
    assert!(registries.collections.register("bad", Bad).is_err());
    assert!(registries.collections.register("team-members", Team).is_ok());
    assert!(registries.collections.has("phones"), "the built-ins are there");
}
