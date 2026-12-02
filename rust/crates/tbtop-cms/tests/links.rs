//! `link` fields resolve to `{href, type, label}`, batched: a page of links to many pages
//! reads the pages and their paths once each.

use std::collections::HashMap;
use std::sync::Arc;
use std::sync::atomic::{AtomicUsize, Ordering};

use async_trait::async_trait;
use pretty_assertions::assert_eq;
use serde_json::{Value, json};
use tbtop_admin::dsl::IntoNode;
use tbtop_cms::blocks::resolve_list;
use tbtop_cms::locale::Locales;
use tbtop_cms::prelude::*;
use tbtop_cms::registry::Registries;
use tbtop_cms::store::{
    ApiTokenRow, BellRow, Claim, ContentStore, EntryRow, LanguageRow, LayoutRow, LayoutWrite, MediaRow, MemoryStore,
    NotFoundFilter, NotFoundHit, NotFoundRow, NotificationLogRow, PageChanges, PageRow, PageScan, RedirectRow,
    SharedBlockRow, SharedPlacement, SlugRow, StoreError, SubmissionChange, SubmissionRow,
};
use tbtop_cms::{Site, SiteConfig};

/// A block with two link fields, resolved by the default resolve.
struct Cta;

impl Block for Cta {
    fn form(&self, s: &S) -> Vec<FieldBuilder> {
        fields![s.text("heading"), link("primary"), link("secondary")]
    }
}

/// Every store call counted by name.
#[derive(Default)]
struct Counting {
    inner: MemoryStore,
    pages: AtomicUsize,
    paths: AtomicUsize,
    entries: AtomicUsize,
}

#[async_trait]
impl ContentStore for Counting {
    async fn languages(&self) -> Result<Vec<LanguageRow>, StoreError> {
        self.inner.languages().await
    }
    async fn admin_profile(&self, user_id: &str) -> Result<Option<tbtop_cms::store::ProfileRow>, StoreError> {
        self.inner.admin_profile(user_id).await
    }
    async fn grant_admin(&self, user_id: &str, now: i64) -> Result<Option<bool>, StoreError> {
        self.inner.grant_admin(user_id, now).await
    }
    async fn revoke_admin(&self, user_id: &str) -> Result<u64, StoreError> {
        self.inner.revoke_admin(user_id).await
    }
    async fn insert_language(&self, row: &LanguageRow, sort_order: i64, now: i64) -> Result<bool, StoreError> {
        self.inner.insert_language(row, sort_order, now).await
    }
    async fn page_id_by_path(&self, locale: &str, path: &str) -> Result<Option<i64>, StoreError> {
        self.inner.page_id_by_path(locale, path).await
    }
    async fn page(&self, id: i64) -> Result<Option<PageRow>, StoreError> {
        self.pages.fetch_add(1, Ordering::SeqCst);
        self.inner.page(id).await
    }
    async fn pages(&self, ids: &[i64]) -> Result<Vec<PageRow>, StoreError> {
        self.pages.fetch_add(1, Ordering::SeqCst);
        self.inner.pages(ids).await
    }
    async fn search_pages(&self, term: &str, limit: u64) -> Result<Vec<PageRow>, StoreError> {
        self.inner.search_pages(term, limit).await
    }
    async fn children(&self, parent_id: i64) -> Result<Vec<PageRow>, StoreError> {
        self.inner.children(parent_id).await
    }
    async fn indexable_pages(&self, now: i64) -> Result<Vec<PageRow>, StoreError> {
        self.inner.indexable_pages(now).await
    }
    async fn page_by_system_key(&self, key: &str) -> Result<Option<PageRow>, StoreError> {
        self.inner.page_by_system_key(key).await
    }
    async fn paths(&self, locale: &str, ids: &[i64]) -> Result<HashMap<i64, String>, StoreError> {
        self.paths.fetch_add(1, Ordering::SeqCst);
        self.inner.paths(locale, ids).await
    }
    async fn redirect(&self, from: &str, locale: Option<&str>) -> Result<Option<RedirectRow>, StoreError> {
        self.inner.redirect(from, locale).await
    }
    async fn layouts(&self) -> Result<Vec<LayoutRow>, StoreError> {
        self.inner.layouts().await
    }
    async fn page_scan(&self) -> Result<Vec<PageScan>, StoreError> {
        self.inner.page_scan().await
    }
    async fn save_layout(&self, slot: &str, write: LayoutWrite, now: i64) -> Result<(), StoreError> {
        self.inner.save_layout(slot, write, now).await
    }
    async fn settings(&self) -> Result<Vec<(String, Option<String>)>, StoreError> {
        self.inner.settings().await
    }
    async fn save_page(&self, id: i64, changes: &PageChanges, now: i64) -> Result<(), StoreError> {
        self.inner.save_page(id, changes, now).await
    }
    async fn redirects_from(&self, from: &str) -> Result<Vec<RedirectRow>, StoreError> {
        self.inner.redirects_from(from).await
    }
    async fn redirect_by_id(&self, id: i64) -> Result<Option<RedirectRow>, StoreError> {
        self.inner.redirect_by_id(id).await
    }
    async fn save_redirect(&self, row: &RedirectRow, now: i64) -> Result<i64, StoreError> {
        self.inner.save_redirect(row, now).await
    }
    async fn delete_redirect(&self, id: i64) -> Result<(), StoreError> {
        self.inner.delete_redirect(id).await
    }
    async fn save_settings(&self, values: &[(String, String)]) -> Result<(), StoreError> {
        self.inner.save_settings(values).await
    }

    async fn insert_submission(&self, row: &SubmissionRow, now: i64) -> Result<i64, StoreError> {
        self.inner.insert_submission(row, now).await
    }

    async fn submission(&self, id: i64) -> Result<Option<SubmissionRow>, StoreError> {
        self.inner.submission(id).await
    }

    async fn update_submissions(
        &self,
        ids: &[i64],
        change: &SubmissionChange,
        only_from: Option<Claim>,
        now: i64,
    ) -> Result<u64, StoreError> {
        self.inner.update_submissions(ids, change, only_from, now).await
    }

    async fn delete_submissions(&self, ids: &[i64]) -> Result<u64, StoreError> {
        self.inner.delete_submissions(ids).await
    }

    async fn insert_notification_log(&self, row: &NotificationLogRow, now: i64) -> Result<i64, StoreError> {
        self.inner.insert_notification_log(row, now).await
    }

    async fn finish_notification_log(&self, id: i64, error: Option<&str>, now: i64) -> Result<(), StoreError> {
        self.inner.finish_notification_log(id, error, now).await
    }

    async fn push_bell(&self, row: &BellRow, now: i64) -> Result<(), StoreError> {
        self.inner.push_bell(row, now).await
    }

    async fn bells(&self, user: Option<&str>, limit: u64) -> Result<Vec<BellRow>, StoreError> {
        self.inner.bells(user, limit).await
    }

    async fn read_bells(&self, user: Option<&str>, id: Option<&str>, now: i64) -> Result<(), StoreError> {
        self.inner.read_bells(user, id, now).await
    }

    async fn delete_bells(&self, user: Option<&str>, id: Option<&str>) -> Result<(), StoreError> {
        self.inner.delete_bells(user, id).await
    }

    async fn slugs(&self, page_ids: &[i64]) -> Result<Vec<SlugRow>, StoreError> {
        self.inner.slugs(page_ids).await
    }

    async fn save_slug(&self, row: &SlugRow, now: i64) -> Result<(), StoreError> {
        self.inner.save_slug(row, now).await
    }

    async fn insert_page(&self, row: &PageRow, now: i64) -> Result<i64, StoreError> {
        self.inner.insert_page(row, now).await
    }

    async fn update_page(&self, row: &PageRow, now: i64) -> Result<(), StoreError> {
        self.inner.update_page(row, now).await
    }

    async fn delete_page(&self, id: i64, now: i64) -> Result<(), StoreError> {
        self.inner.delete_page(id, now).await
    }

    async fn entries(&self, collection: &str, drafts: bool) -> Result<Vec<EntryRow>, StoreError> {
        self.entries.fetch_add(1, Ordering::SeqCst);
        self.inner.entries(collection, drafts).await
    }
    async fn entry(&self, id: i64) -> Result<Option<EntryRow>, StoreError> {
        self.inner.entry(id).await
    }
    async fn search_entries(&self, collection: &str, term: &str, limit: u64) -> Result<Vec<EntryRow>, StoreError> {
        self.inner.search_entries(collection, term, limit).await
    }
    async fn insert_entry(&self, row: &EntryRow, now: i64) -> Result<i64, StoreError> {
        self.inner.insert_entry(row, now).await
    }
    async fn update_entry(&self, row: &EntryRow, now: i64) -> Result<bool, StoreError> {
        self.inner.update_entry(row, now).await
    }
    async fn delete_entry(&self, id: i64) -> Result<(), StoreError> {
        self.inner.delete_entry(id).await
    }
    async fn set_redirect_token(&self, id: i64, token: i64) -> Result<(), StoreError> {
        self.inner.set_redirect_token(id, token).await
    }
    async fn redirects_page(
        &self,
        locale: Option<&str>,
        offset: u64,
        limit: u64,
    ) -> Result<(Vec<RedirectRow>, u64), StoreError> {
        self.inner.redirects_page(locale, offset, limit).await
    }
    async fn record_not_found(&self, hit: &NotFoundHit, now: i64) -> Result<(), StoreError> {
        self.inner.record_not_found(hit, now).await
    }
    async fn not_found_hits(&self, filter: &NotFoundFilter) -> Result<(Vec<NotFoundRow>, u64), StoreError> {
        self.inner.not_found_hits(filter).await
    }
    async fn not_found_hit(&self, id: i64) -> Result<Option<NotFoundRow>, StoreError> {
        self.inner.not_found_hit(id).await
    }
    async fn set_not_found_ignored(&self, ids: &[i64], ignored: bool) -> Result<Vec<i64>, StoreError> {
        self.inner.set_not_found_ignored(ids, ignored).await
    }
    async fn ignore_not_found_path(&self, locale: &str, path: &str) -> Result<(), StoreError> {
        self.inner.ignore_not_found_path(locale, path).await
    }
    async fn delete_not_found(&self, ids: &[i64]) -> Result<u64, StoreError> {
        self.inner.delete_not_found(ids).await
    }
    async fn prune_not_found(&self, before: i64) -> Result<u64, StoreError> {
        self.inner.prune_not_found(before).await
    }
    async fn shared_blocks(&self) -> Result<Vec<SharedBlockRow>, StoreError> {
        self.inner.shared_blocks().await
    }
    async fn shared_block(&self, id: i64) -> Result<Option<SharedBlockRow>, StoreError> {
        self.inner.shared_block(id).await
    }
    async fn insert_shared_block(&self, row: &SharedBlockRow, now: i64) -> Result<i64, StoreError> {
        self.inner.insert_shared_block(row, now).await
    }
    async fn update_shared_block(&self, row: &SharedBlockRow, now: i64) -> Result<bool, StoreError> {
        self.inner.update_shared_block(row, now).await
    }
    async fn delete_shared_block(&self, id: i64) -> Result<(), StoreError> {
        self.inner.delete_shared_block(id).await
    }
    async fn shared_placements(&self) -> Result<Vec<SharedPlacement>, StoreError> {
        self.inner.shared_placements().await
    }
    async fn media(&self, ids: &[i64]) -> Result<Vec<MediaRow>, StoreError> {
        self.inner.media(ids).await
    }
    async fn api_token(&self, id: i64) -> Result<Option<ApiTokenRow>, StoreError> {
        self.inner.api_token(id).await
    }

    async fn insert_api_token(&self, row: &ApiTokenRow, now: i64) -> Result<i64, StoreError> {
        self.inner.insert_api_token(row, now).await
    }

    async fn touch_api_token(&self, id: i64, now: i64) -> Result<(), StoreError> {
        self.inner.touch_api_token(id, now).await
    }
}

fn page(id: i64, status: &str, name: Value) -> PageRow {
    PageRow { id, page_type: "page".into(), status: status.into(), name: Some(name), ..PageRow::default() }
}

fn slug(page_id: i64, locale: &str, path: &str) -> SlugRow {
    SlugRow { page_id, locale: locale.into(), path: path.into(), ..SlugRow::default() }
}

fn store() -> Arc<Counting> {
    let inner = MemoryStore {
        pages: vec![
            page(1, "published", json!({ "en": "About", "uk": "Про нас" })),
            page(2, "published", json!({ "en": "Contacts" })),
            page(3, "draft", json!({ "en": "Draft" })),
        ]
        .into(),
        page_slugs: vec![
            slug(1, "en", "about"),
            slug(1, "uk", "pro-nas"),
            slug(2, "en", "contacts"),
            slug(3, "en", "draft"),
        ]
        .into(),
        ..MemoryStore::default()
    };
    Arc::new(Counting { inner, ..Counting::default() })
}

fn site(store: Arc<Counting>) -> Site {
    let registries = Registries::default();
    registries.blocks.register("Cta", Cta).unwrap();
    Site { registries: Arc::new(registries), store, config: SiteConfig::default() }
}

fn ctx(site: &Site, locale: &str) -> ResolveContext {
    let locales = Locales { locale: locale.into(), fallback: "en".into(), all: vec!["en".into(), "uk".into()] };
    ResolveContext::new(site, locales, None, 0)
}

async fn resolve(value: Value, locale: &str) -> Value {
    ctx(&site(store()), locale).link(&value).await
}

#[tokio::test]
async fn a_page_link_takes_the_page_url_and_name_in_the_locale() {
    let value = json!({ "type": "page", "page": "1", "anchor": "team" });
    assert_eq!(resolve(value.clone(), "en").await, json!({ "href": "/about#team", "type": "page", "label": "About" }));
    assert_eq!(resolve(value, "uk").await, json!({ "href": "/uk/pro-nas#team", "type": "page", "label": "Про нас" }));
}

#[tokio::test]
async fn authored_text_wins_and_falls_back_to_the_default_locale() {
    let value = json!({ "type": "page", "page": 1, "label": { "en": "Write to us" } });
    assert_eq!(resolve(value, "uk").await["label"], "Write to us");
}

#[tokio::test]
async fn a_draft_or_missing_page_or_a_page_without_a_path_resolves_to_null() {
    assert_eq!(resolve(json!({ "type": "page", "page": "3" }), "en").await, Value::Null);
    assert_eq!(resolve(json!({ "type": "page", "page": "99" }), "en").await, Value::Null);
    assert_eq!(resolve(json!({ "type": "page", "page": "2" }), "uk").await, Value::Null);
}

#[tokio::test]
async fn external_email_and_phone_links_resolve_without_a_lookup() {
    let cases = [
        (json!({ "type": "external", "value": "https://tbtop.dev" }), json!("https://tbtop.dev")),
        (json!({ "type": "external", "value": "tg://resolve?domain=tbtop" }), json!("tg://resolve?domain=tbtop")),
        (json!({ "type": "email", "value": "hi@tbtop.dev" }), json!("mailto:hi@tbtop.dev")),
        (json!({ "type": "phone", "value": "+38 (044) 123-45-67" }), json!("tel:+380441234567")),
    ];
    for (value, href) in cases {
        assert_eq!(resolve(value, "en").await["href"], href);
    }
}

#[tokio::test]
async fn a_malformed_link_resolves_to_null() {
    for value in [
        json!({ "type": "external", "value": "javascript:alert(1)" }),
        json!({ "type": "email", "value": "not-an-email" }),
        json!({ "type": "phone", "value": "12" }),
        json!({ "type": "page", "page": "1", "anchor": "#bad anchor" }),
        json!({ "type": "ftp", "value": "ftp://x" }),
        json!("https://tbtop.dev"),
    ] {
        assert_eq!(resolve(value, "en").await, Value::Null);
    }
}

#[tokio::test]
async fn the_links_of_every_block_on_a_page_load_in_one_batch() {
    let store = store();
    let site = site(store.clone());
    let block = |id: &str, primary: i64, secondary: i64| {
        json!({ "id": id, "kind": "Cta", "data": {
            "primary": { "type": "page", "page": primary.to_string() },
            "secondary": { "type": "page", "page": secondary.to_string() },
        } })
    };
    let content = [block("a", 1, 2), block("b", 2, 3), block("c", 1, 99)];

    let blocks = resolve_list(&content, &ctx(&site, "en")).await;

    assert_eq!(blocks.len(), 3);
    assert_eq!(blocks[0].props["secondary"]["href"], "/contacts");
    assert_eq!(blocks[2].props["secondary"], Value::Null);
    assert_eq!(store.pages.load(Ordering::SeqCst), 1, "one pages query for six links");
    assert_eq!(store.paths.load(Ordering::SeqCst), 1, "one paths query for six links");
}

/// A block with a pages field next to a link field.
struct Related;

impl Block for Related {
    fn form(&self, _s: &S) -> Vec<FieldBuilder> {
        fields![pages("posts"), link("more")]
    }
}

#[tokio::test]
async fn a_pages_field_keeps_the_picked_order_and_drops_what_cannot_render() {
    let store = store();
    let site = site(store.clone());
    site.registries.blocks.register("Related", Related).unwrap();
    let content = [json!({ "id": "r", "kind": "Related", "data": {
        "posts": ["2", 1, "1", 3, "99", "x", -4],
        "more": { "type": "page", "page": "2" },
    } })];

    let en = resolve_list(&content, &ctx(&site, "en")).await;
    let uk = resolve_list(&content, &ctx(&site, "uk")).await;

    assert_eq!(
        en[0].props["posts"],
        json!([
            { "id": "2", "name": "Contacts", "url": "/contacts" },
            { "id": "1", "name": "About", "url": "/about" },
        ])
    );
    assert_eq!(uk[0].props["posts"], json!([{ "id": "1", "name": "Про нас", "url": "/uk/pro-nas" }]));
    assert_eq!(store.pages.load(Ordering::SeqCst), 2, "one pages query per request, the link included");
}

/// Two collection fields on the same collection.
struct Phonebook;

impl Block for Phonebook {
    fn form(&self, _s: &S) -> Vec<FieldBuilder> {
        fields![collection("all", "phones"), collection("first", "phones").single(),]
    }
}

#[tokio::test]
async fn a_collection_loads_once_per_request() {
    let store = store();
    store.inner.entries.write().unwrap().push(EntryRow {
        id: 1,
        collection: "phones".into(),
        data: json!({ "number": "+380" }).as_object().unwrap().clone(),
        status: EntryRow::PUBLISHED.into(),
        ..EntryRow::default()
    });
    let site = site(store.clone());
    site.registries.blocks.register("Phonebook", Phonebook).unwrap();
    let block = |id: &str| json!({ "id": id, "kind": "Phonebook", "data": {} });

    let blocks = resolve_list(&[block("a"), block("b")], &ctx(&site, "en")).await;

    assert_eq!(blocks[1].props["all"], json!([{ "id": 1, "number": "+380" }]));
    assert_eq!(blocks[1].props["first"]["number"], "+380");
    assert_eq!(store.entries.load(Ordering::SeqCst), 1, "one entries query for four fields");
}

#[test]
fn a_pages_field_is_a_searchable_multiple_select_on_the_wire() {
    let node = pages("posts").into_node();
    assert_eq!(node.kind, "select");
    assert_eq!(node.options["multiple"], true);
    assert_eq!(node.options["searchable"], true);
}
