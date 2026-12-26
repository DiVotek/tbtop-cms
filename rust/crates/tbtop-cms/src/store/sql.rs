//! `ContentStore` on Laravel for Rust's query builder (`db::table`).

use std::collections::HashMap;

use async_trait::async_trait;
use laravel::db::{self, col};
use laravel::time::Timestamp;
use serde_json::{Map, Value};

use super::{
    ApiTokenRow, BellRow, Claim, ContentStore, EntryRow, LanguageRow, LayoutRow, LayoutWrite, LeadStatus, MediaRow,
    NotFoundFilter, NotFoundHit, NotFoundRow, NotificationLogRow, PageChanges, PageRow, PageScan, ProfileRow,
    RedirectRow, SharedBlockRow, SharedPlacement, SlugRow, StoreError, SubmissionChange, SubmissionRow,
    SubmissionStatus, shared_refs,
};

fn err(e: impl std::fmt::Display) -> StoreError {
    StoreError(e.to_string())
}

#[derive(db::FromRow)]
struct PageRecord {
    id: i64,
    #[db(rename = "type")]
    page_type: String,
    subtype: Option<String>,
    parent_id: Option<i64>,
    status: String,
    published_at: Option<Timestamp>,
    unpublish_at: Option<Timestamp>,
    updated_at: Option<Timestamp>,
    created_at: Option<Timestamp>,
    is_indexable: bool,
    is_system: bool,
    #[db(json)]
    seo: Option<Value>,
    system_key: Option<String>,
    #[db(json)]
    content: Option<Value>,
    #[db(json)]
    fields: Option<Value>,
    #[db(json)]
    name: Option<Value>,
    #[db(json)]
    title: Option<Value>,
    #[db(json)]
    heading: Option<Value>,
    #[db(json)]
    summary: Option<Value>,
    #[db(json)]
    body: Option<Value>,
    image: Option<String>,
    sort_order: i64,
}

impl From<PageRecord> for PageRow {
    fn from(r: PageRecord) -> Self {
        PageRow {
            id: r.id,
            page_type: r.page_type,
            subtype: r.subtype,
            parent_id: r.parent_id,
            status: r.status,
            published_at: r.published_at.map(|t| t.as_second()),
            unpublish_at: r.unpublish_at.map(|t| t.as_second()),
            updated_at: r.updated_at.map(|t| t.as_second()),
            created_at: r.created_at.map(|t| t.as_second()),
            is_indexable: Some(r.is_indexable),
            is_system: r.is_system,
            seo: r.seo,
            system_key: r.system_key,
            content: r.content,
            fields: r.fields,
            name: r.name,
            title: r.title,
            heading: r.heading,
            summary: r.summary,
            body: r.body,
            image: r.image,
            sort_order: r.sort_order,
        }
    }
}

#[derive(db::FromRow)]
struct ProfileRecord {
    user_id: String,
    is_owner: bool,
    locale: Option<String>,
    display_name: Option<String>,
}

const PROFILES: &str = "tbtop_user_profiles";

#[derive(db::FromRow)]
struct LanguageRecord {
    name: String,
    locale: String,
    og_locale: Option<String>,
    is_default: bool,
    is_admin_active: bool,
    is_frontend_active: bool,
}

#[derive(db::FromRow)]
struct RedirectRecord {
    id: i64,
    locale: Option<String>,
    from_path: String,
    to_path: String,
    status_code: i64,
    is_auto: bool,
    created_via_token_id: Option<i64>,
    created_at: Option<Timestamp>,
}

impl From<RedirectRecord> for RedirectRow {
    fn from(r: RedirectRecord) -> Self {
        RedirectRow {
            id: r.id,
            locale: r.locale,
            from_path: r.from_path,
            to_path: r.to_path,
            status_code: u16::try_from(r.status_code).unwrap_or(301),
            is_auto: r.is_auto,
            created_via_token_id: r.created_via_token_id,
            created_at: r.created_at.map(|t| t.as_second()),
        }
    }
}

const REDIRECT_COLUMNS: [&str; 8] =
    ["id", "locale", "from_path", "to_path", "status_code", "is_auto", "created_via_token_id", "created_at"];

#[derive(db::FromRow)]
struct NotFoundRecord {
    id: i64,
    locale: String,
    path: String,
    hits: i64,
    last_referer: Option<String>,
    last_user_agent: Option<String>,
    first_seen_at: Timestamp,
    last_seen_at: Timestamp,
    is_ignored: bool,
}

impl From<NotFoundRecord> for NotFoundRow {
    fn from(r: NotFoundRecord) -> Self {
        NotFoundRow {
            id: r.id,
            locale: r.locale,
            path: r.path,
            hits: r.hits,
            last_referer: r.last_referer,
            last_user_agent: r.last_user_agent,
            first_seen_at: r.first_seen_at.as_second(),
            last_seen_at: r.last_seen_at.as_second(),
            is_ignored: r.is_ignored,
            has_redirect: false,
        }
    }
}

const NOT_FOUND: &str = "tbtop_not_found_hits";
const NOT_FOUND_COLUMNS: [&str; 9] =
    ["id", "locale", "path", "hits", "last_referer", "last_user_agent", "first_seen_at", "last_seen_at", "is_ignored"];

/// The 404 log's key: the sha256 of the path (MySQL cannot index an unbounded text column).
fn path_hash(path: &str) -> String {
    use sha2::{Digest, Sha256};
    Sha256::digest(path.as_bytes()).iter().map(|b| format!("{b:02x}")).collect()
}

#[derive(db::FromRow)]
struct SharedBlockRecord {
    id: i64,
    name: String,
    kind: String,
    #[db(json)]
    data: Option<Value>,
    lock_version: i64,
    updated_at: Option<Timestamp>,
}

impl From<SharedBlockRecord> for SharedBlockRow {
    fn from(r: SharedBlockRecord) -> Self {
        SharedBlockRow {
            id: r.id,
            name: r.name,
            kind: r.kind,
            data: r.data.and_then(|d| d.as_object().cloned()).unwrap_or_default(),
            lock_version: r.lock_version,
            updated_at: r.updated_at.map(|t| t.as_second()),
        }
    }
}

const SHARED: &str = "tbtop_shared_blocks";
const SHARED_COLUMNS: [&str; 6] = ["id", "name", "kind", "data", "lock_version", "updated_at"];

#[derive(db::FromRow)]
struct ContentRecord {
    id: i64,
    #[db(json)]
    name: Option<Value>,
    #[db(json)]
    content: Option<Value>,
}

#[derive(db::FromRow)]
struct ScanRecord {
    id: i64,
    #[db(rename = "type")]
    page_type: String,
    #[db(json)]
    content: Option<Value>,
}

/// Sets `has_redirect` on 404 rows: one query for their paths.
async fn flag_redirects(rows: &mut [NotFoundRow]) -> Result<(), StoreError> {
    if rows.is_empty() {
        return Ok(());
    }
    let paths: Vec<String> = rows.iter().map(|r| r.path.clone()).collect();
    let redirects: Vec<(String, Option<String>)> = db::table("tbtop_redirects")
        .select(["from_path", "locale"])
        .filter(col("from_path").is_in(paths))
        .get()
        .await
        .map_err(err)?;
    for row in rows {
        row.has_redirect = redirects
            .iter()
            .any(|(from, locale)| *from == row.path && locale.as_deref().is_none_or(|l| l == row.locale));
    }
    Ok(())
}

/// A redirect from the hit's path, in the hit's locale or in every locale (PHP
/// `NotFoundHits::redirectExists`).
fn redirect_exists() -> db::Condition {
    let same_locale = db::any([
        col("tbtop_redirects.locale").eq(col("tbtop_not_found_hits.locale")),
        col("tbtop_redirects.locale").is_null(),
    ]);
    db::exists(
        db::table("tbtop_redirects")
            .filter(col("tbtop_redirects.from_path").eq(col("tbtop_not_found_hits.path")) & same_locale),
    )
}

#[derive(db::FromRow)]
struct SubmissionRecord {
    id: i64,
    page_id: Option<i64>,
    block_id: String,
    kind: String,
    locale: String,
    #[db(json)]
    payload: Option<Value>,
    #[db(json)]
    payload_order: Option<Value>,
    status: String,
    lead_status: String,
    error: Option<String>,
    handled_at: Option<Timestamp>,
    created_at: Option<Timestamp>,
    updated_at: Option<Timestamp>,
}

impl From<SubmissionRecord> for SubmissionRow {
    fn from(r: SubmissionRecord) -> Self {
        let payload = match r.payload {
            Some(Value::Object(map)) => map,
            _ => Map::new(),
        };
        SubmissionRow {
            id: r.id,
            page_id: r.page_id,
            block_id: r.block_id,
            kind: r.kind,
            locale: r.locale,
            payload: ordered(payload, r.payload_order.as_ref()),
            status: SubmissionStatus::parse(&r.status).unwrap_or_default(),
            lead_status: LeadStatus::parse(&r.lead_status).unwrap_or_default(),
            error: r.error,
            handled_at: r.handled_at.map(|t| t.as_second()),
            created_at: r.created_at.map(|t| t.as_second()),
            updated_at: r.updated_at.map(|t| t.as_second()),
        }
    }
}

/// The payload in submit order: a JSON column (MySQL's) may reorder object keys, so the
/// order is kept beside it (PHP `OrderedPayload`). Keys missing from the order go last.
fn ordered(mut payload: Map<String, Value>, order: Option<&Value>) -> Map<String, Value> {
    let mut sorted = Map::new();
    for key in order.and_then(Value::as_array).into_iter().flatten().filter_map(Value::as_str) {
        if let Some(value) = payload.remove(key) {
            sorted.insert(key.to_string(), value);
        }
    }
    sorted.extend(payload);
    sorted
}

const SUBMISSION_COLUMNS: [&str; 13] = [
    "id",
    "page_id",
    "block_id",
    "kind",
    "locale",
    "payload",
    "payload_order",
    "status",
    "lead_status",
    "error",
    "handled_at",
    "created_at",
    "updated_at",
];

#[derive(db::FromRow)]
struct BellRecord {
    id: String,
    user_id: Option<String>,
    title: String,
    body: Option<String>,
    #[db(json)]
    actions: Option<Value>,
    read_at: Option<Timestamp>,
    created_at: Option<Timestamp>,
}

impl From<BellRecord> for BellRow {
    fn from(r: BellRecord) -> Self {
        BellRow {
            id: r.id,
            user_id: r.user_id,
            title: r.title,
            body: r.body,
            actions: r.actions.unwrap_or(Value::Array(Vec::new())),
            read_at: r.read_at.map(|t| t.as_second()),
            created_at: r.created_at.map(|t| t.as_second()),
        }
    }
}

/// The bell entries `user` sees: theirs and the panel-wide ones.
fn seen_by(user: Option<&str>, id: Option<&str>) -> db::Condition {
    let mut seen = match user {
        Some(user) => col("user_id").is_null() | col("user_id").eq(user),
        None => col("user_id").is_null(),
    };
    if let Some(id) = id {
        seen &= col("id").eq(id);
    }
    seen
}

#[derive(db::FromRow)]
struct LayoutRecord {
    slot: String,
    #[db(json)]
    content: Option<Value>,
    #[db(json)]
    data: Option<Value>,
    updated_at: Option<Timestamp>,
}

/// What a token's `tokenable_type` says: the port has no user model of its own yet.
const TOKENABLE_TYPE: &str = "tbtop-cms";

#[derive(db::FromRow)]
struct EntryRecord {
    id: i64,
    collection: String,
    #[db(json)]
    data: Option<Value>,
    title: Option<String>,
    status: String,
    sort_order: i64,
    lock_version: i64,
    updated_at: Option<Timestamp>,
}

impl From<EntryRecord> for EntryRow {
    fn from(r: EntryRecord) -> Self {
        Self {
            id: r.id,
            collection: r.collection,
            data: r.data.and_then(|d| d.as_object().cloned()).unwrap_or_default(),
            title: r.title.unwrap_or_default(),
            status: r.status,
            sort_order: r.sort_order,
            lock_version: r.lock_version,
            updated_at: r.updated_at.map(|t| t.as_second()),
        }
    }
}

const ENTRY_COLUMNS: [&str; 8] =
    ["id", "collection", "data", "title", "status", "sort_order", "lock_version", "updated_at"];

#[derive(db::FromRow)]
struct MediaRecord {
    id: i64,
    disk: Option<String>,
    path: Option<String>,
    mime: Option<String>,
    alt: Option<String>,
    width: Option<i64>,
    height: Option<i64>,
    #[db(json)]
    sizes: Option<Value>,
}

impl From<MediaRecord> for MediaRow {
    fn from(r: MediaRecord) -> Self {
        Self {
            id: r.id,
            disk: r.disk.filter(|d| !d.is_empty()).unwrap_or_else(|| "public".into()),
            path: r.path.unwrap_or_default(),
            mime: r.mime.unwrap_or_default(),
            alt: r.alt,
            width: r.width,
            height: r.height,
            sizes: r.sizes,
        }
    }
}

#[derive(db::FromRow)]
struct TokenRecord {
    id: i64,
    name: String,
    tokenable_id: Option<i64>,
    token: String,
    #[db(json)]
    abilities: Option<Value>,
    expires_at: Option<Timestamp>,
    last_used_at: Option<Timestamp>,
}

/// The columns a page write sets (insert and update alike).
fn page_values(row: &PageRow) -> Result<db::Values, StoreError> {
    let json = |v: &Option<Value>| v.as_ref().map(Value::to_string);
    let time = |t: Option<i64>| t.map(Timestamp::from_second).transpose().map_err(err);
    Ok(db::Values::new()
        .set("subtype", row.subtype.clone())
        .set("parent_id", row.parent_id)
        .set("status", row.status.clone())
        .set("published_at", time(row.published_at)?)
        .set("unpublish_at", time(row.unpublish_at)?)
        .set("is_indexable", row.is_indexable.unwrap_or(true))
        .set("seo", json(&row.seo))
        .set("content", json(&row.content))
        .set("fields", json(&row.fields))
        .set("name", json(&row.name))
        .set("title", json(&row.title))
        .set("heading", json(&row.heading))
        .set("summary", json(&row.summary))
        .set("body", json(&row.body))
        .set("image", row.image.clone())
        .set("sort_order", row.sort_order))
}

const PAGE_COLUMNS: [&str; 22] = [
    "id",
    "type",
    "subtype",
    "parent_id",
    "status",
    "published_at",
    "unpublish_at",
    "updated_at",
    "created_at",
    "is_indexable",
    "is_system",
    "seo",
    "system_key",
    "content",
    "fields",
    "name",
    "title",
    "heading",
    "summary",
    "body",
    "image",
    "sort_order",
];

macro_rules! pages {
    () => {
        db::table("tbtop_pages").select(PAGE_COLUMNS).filter(col("deleted_at").is_null())
    };
}

/// The app's default connection.
#[derive(Clone, Default)]
pub struct SqlStore;

#[async_trait]
impl ContentStore for SqlStore {
    async fn languages(&self) -> Result<Vec<LanguageRow>, StoreError> {
        let rows: Vec<LanguageRecord> = db::table("tbtop_languages")
            .select(["name", "locale", "og_locale", "is_default", "is_admin_active", "is_frontend_active"])
            .filter(col("deleted_at").is_null())
            .order_by("sort_order")
            .order_by("id")
            .get()
            .await
            .map_err(err)?;
        Ok(rows
            .into_iter()
            .map(|r| LanguageRow {
                name: r.name,
                locale: r.locale,
                og_locale: r.og_locale,
                is_default: r.is_default,
                is_admin_active: r.is_admin_active,
                is_frontend_active: r.is_frontend_active,
            })
            .collect())
    }

    async fn insert_language(&self, row: &LanguageRow, sort_order: i64, now: i64) -> Result<bool, StoreError> {
        // The locale column is unique, so a soft-deleted row counts as existing too.
        let existing: Option<LanguageRecord> = db::table("tbtop_languages")
            .select(["name", "locale", "og_locale", "is_default", "is_admin_active", "is_frontend_active"])
            .filter(col("locale").eq(row.locale.clone()))
            .first()
            .await
            .map_err(err)?;
        if existing.is_some() {
            return Ok(false);
        }
        let now = Timestamp::from_second(now).map_err(err)?;
        let values = db::Values::new()
            .set("name", row.name.clone())
            .set("locale", row.locale.clone())
            .set("og_locale", row.og_locale.clone())
            .set("is_default", row.is_default)
            .set("is_admin_active", row.is_admin_active)
            .set("is_frontend_active", row.is_frontend_active)
            .set("sort_order", sort_order)
            .set("created_at", now)
            .set("updated_at", now);
        db::table("tbtop_languages").insert(values).await.map_err(err)?;
        Ok(true)
    }

    async fn page_id_by_path(&self, locale: &str, path: &str) -> Result<Option<i64>, StoreError> {
        db::table("tbtop_page_slugs")
            .filter(col("locale").eq(locale) & col("path").eq(path))
            .value("page_id")
            .await
            .map_err(err)
    }

    async fn page(&self, id: i64) -> Result<Option<PageRow>, StoreError> {
        let row: Option<PageRecord> = pages!().filter(col("id").eq(id)).first().await.map_err(err)?;
        Ok(row.map(PageRow::from))
    }

    async fn pages(&self, ids: &[i64]) -> Result<Vec<PageRow>, StoreError> {
        let rows: Vec<PageRecord> = pages!().filter(col("id").is_in(ids)).get().await.map_err(err)?;
        Ok(rows.into_iter().map(PageRow::from).collect())
    }

    async fn search_pages(&self, term: &str, limit: u64) -> Result<Vec<PageRow>, StoreError> {
        let rows: Vec<PageRecord> = pages!()
            .filter(col("name").like(format!("%{term}%")))
            .order_by(col("sort_order").asc())
            .order_by(col("id").asc())
            .limit(limit)
            .get()
            .await
            .map_err(err)?;
        Ok(rows.into_iter().map(PageRow::from).collect())
    }

    async fn children(&self, parent_id: i64) -> Result<Vec<PageRow>, StoreError> {
        let rows: Vec<PageRecord> = pages!()
            .filter(col("parent_id").eq(parent_id))
            .order_by(col("sort_order").asc())
            .order_by(col("id").asc())
            .get()
            .await
            .map_err(err)?;
        Ok(rows.into_iter().map(PageRow::from).collect())
    }

    async fn indexable_pages(&self, now: i64) -> Result<Vec<PageRow>, StoreError> {
        let now = Timestamp::from_second(now).map_err(err)?;
        let live = col("status").eq("published")
            & (col("published_at").is_null() | col("published_at").le(now))
            & (col("unpublish_at").is_null() | col("unpublish_at").gt(now));
        let rows: Vec<PageRecord> =
            pages!().filter(live & col("is_indexable").eq(true)).order_by(col("id").asc()).get().await.map_err(err)?;
        Ok(rows.into_iter().map(PageRow::from).collect())
    }

    async fn page_by_system_key(&self, key: &str) -> Result<Option<PageRow>, StoreError> {
        let row: Option<PageRecord> = pages!().filter(col("system_key").eq(key)).first().await.map_err(err)?;
        Ok(row.map(PageRow::from))
    }

    async fn paths(&self, locale: &str, ids: &[i64]) -> Result<HashMap<i64, String>, StoreError> {
        let rows: Vec<(i64, String)> = db::table("tbtop_page_slugs")
            .select(["page_id", "path"])
            .filter(col("locale").eq(locale) & col("page_id").is_in(ids))
            .get()
            .await
            .map_err(err)?;
        Ok(rows.into_iter().collect())
    }

    async fn redirect(&self, from: &str, locale: Option<&str>) -> Result<Option<RedirectRow>, StoreError> {
        let locale_matches = match locale {
            Some(locale) => col("locale").eq(locale),
            None => col("locale").is_null(),
        };
        let row: Option<RedirectRecord> = db::table("tbtop_redirects")
            .select(REDIRECT_COLUMNS)
            .filter(locale_matches & col("from_path").eq(from))
            .first()
            .await
            .map_err(err)?;
        Ok(row.map(RedirectRow::from))
    }

    async fn layouts(&self) -> Result<Vec<LayoutRow>, StoreError> {
        let rows: Vec<LayoutRecord> =
            db::table("tbtop_layouts").select(["slot", "content", "data", "updated_at"]).get().await.map_err(err)?;
        Ok(rows
            .into_iter()
            .map(|r| LayoutRow {
                slot: r.slot,
                content: r.content,
                data: r.data,
                updated_at: r.updated_at.map(|t| t.as_second()),
            })
            .collect())
    }

    async fn save_layout(&self, slot: &str, write: LayoutWrite, now: i64) -> Result<(), StoreError> {
        let now = Timestamp::from_second(now).map_err(err)?;
        let (column, value) = match write {
            LayoutWrite::Content(value) => ("content", value.to_string()),
            LayoutWrite::Data(value) => ("data", value.to_string()),
        };
        let row = db::Values::new()
            .set("slot", slot.to_string())
            .set(column, value.clone())
            .set("created_at", now)
            .set("updated_at", now);
        let updates = db::Values::new().set(column, value).set("updated_at", now);
        db::table("tbtop_layouts").upsert(row, ["slot"], updates).await.map_err(err)?;
        Ok(())
    }

    async fn settings(&self) -> Result<Vec<(String, Option<String>)>, StoreError> {
        db::table("tbtop_settings").select(["key", "value"]).order_by("id").get().await.map_err(err)
    }

    async fn save_page(&self, id: i64, changes: &PageChanges, now: i64) -> Result<(), StoreError> {
        let json = |v: &Value| v.to_string();
        let updated_at = Timestamp::from_second(now).map_err(err)?;
        let values = db::Values::new()
            .set("name", json(&changes.name))
            .set("title", json(&changes.title))
            .set("heading", json(&changes.heading))
            .set("summary", json(&changes.summary))
            .set("status", changes.status.clone())
            .set("fields", json(&changes.fields))
            .set("seo", json(&changes.seo))
            .set("content", json(&changes.content))
            .set("image", changes.image.clone())
            .set("updated_at", updated_at);
        db::table("tbtop_pages").filter(col("id").eq(id)).update(values).await.map_err(err)?;
        Ok(())
    }

    async fn slugs(&self, page_ids: &[i64]) -> Result<Vec<SlugRow>, StoreError> {
        let rows: Vec<(i64, String, String, String)> = db::table("tbtop_page_slugs")
            .select(["page_id", "locale", "slug", "path"])
            .filter(col("page_id").is_in(page_ids))
            .order_by("id")
            .get()
            .await
            .map_err(err)?;
        Ok(rows.into_iter().map(|(page_id, locale, slug, path)| SlugRow { page_id, locale, slug, path }).collect())
    }

    async fn save_slug(&self, row: &SlugRow, now: i64) -> Result<(), StoreError> {
        let now = Timestamp::from_second(now).map_err(err)?;
        let mine = col("page_id").eq(row.page_id) & col("locale").eq(row.locale.as_str());
        let values =
            db::Values::new().set("slug", row.slug.clone()).set("path", row.path.clone()).set("updated_at", now);
        if db::table("tbtop_page_slugs").filter(mine.clone()).exists().await.map_err(err)? {
            db::table("tbtop_page_slugs").filter(mine).update(values).await.map_err(err)?;
        } else {
            let values = values.set("page_id", row.page_id).set("locale", row.locale.clone()).set("created_at", now);
            db::table("tbtop_page_slugs").insert(values).await.map_err(err)?;
        }
        Ok(())
    }

    async fn insert_page(&self, row: &PageRow, now: i64) -> Result<i64, StoreError> {
        let now = Timestamp::from_second(now).map_err(err)?;
        let values = page_values(row)?
            .set("type", row.page_type.clone())
            .set("is_system", row.is_system)
            .set("system_key", row.system_key.clone())
            .set("created_at", now)
            .set("updated_at", now);
        db::table("tbtop_pages").insert_get_id(values, "id").await.map_err(err)
    }

    async fn update_page(&self, row: &PageRow, now: i64) -> Result<(), StoreError> {
        let now = Timestamp::from_second(now).map_err(err)?;
        let values = page_values(row)?.set("updated_at", now);
        db::table("tbtop_pages").filter(col("id").eq(row.id)).update(values).await.map_err(err)?;
        Ok(())
    }

    async fn delete_page(&self, id: i64, now: i64) -> Result<(), StoreError> {
        let now = Timestamp::from_second(now).map_err(err)?;
        db::table("tbtop_pages")
            .filter(col("id").eq(id))
            .update(db::Values::new().set("deleted_at", now))
            .await
            .map_err(err)?;
        db::table("tbtop_page_slugs").filter(col("page_id").eq(id)).delete().await.map_err(err)?;
        Ok(())
    }

    async fn entries(&self, collection: &str, drafts: bool) -> Result<Vec<EntryRow>, StoreError> {
        let mut query = db::table("tbtop_entries").select(ENTRY_COLUMNS).filter(col("collection").eq(collection));
        if !drafts {
            query = query.filter(col("status").eq(EntryRow::PUBLISHED));
        }
        let rows: Vec<EntryRecord> =
            query.order_by(col("sort_order").asc()).order_by(col("id").asc()).get().await.map_err(err)?;
        Ok(rows.into_iter().map(EntryRow::from).collect())
    }

    async fn entry(&self, id: i64) -> Result<Option<EntryRow>, StoreError> {
        let row: Option<EntryRecord> =
            db::table("tbtop_entries").select(ENTRY_COLUMNS).filter(col("id").eq(id)).first().await.map_err(err)?;
        Ok(row.map(EntryRow::from))
    }

    async fn search_entries(&self, collection: &str, term: &str, limit: u64) -> Result<Vec<EntryRow>, StoreError> {
        let rows: Vec<EntryRecord> = db::table("tbtop_entries")
            .select(ENTRY_COLUMNS)
            .filter(col("collection").eq(collection))
            .filter(col("title").like(format!("%{term}%")))
            .order_by(col("sort_order").asc())
            .order_by(col("id").asc())
            .limit(limit)
            .get()
            .await
            .map_err(err)?;
        Ok(rows.into_iter().map(EntryRow::from).collect())
    }

    async fn insert_entry(&self, row: &EntryRow, now: i64) -> Result<i64, StoreError> {
        let now = Timestamp::from_second(now).map_err(err)?;
        let last: Option<(i64,)> = db::table("tbtop_entries")
            .select(["sort_order"])
            .filter(col("collection").eq(row.collection.as_str()))
            .order_by(col("sort_order").desc())
            .first()
            .await
            .map_err(err)?;
        let values = db::Values::new()
            .set("collection", row.collection.clone())
            .set("data", Value::Object(row.data.clone()).to_string())
            .set("title", row.title.clone())
            .set("status", row.status.clone())
            .set("sort_order", last.map_or(0, |(s,)| s + 1))
            .set("lock_version", 0)
            .set("created_at", now)
            .set("updated_at", now);
        db::table("tbtop_entries").insert_get_id(values, "id").await.map_err(err)
    }

    async fn update_entry(&self, row: &EntryRow, now: i64) -> Result<bool, StoreError> {
        let now = Timestamp::from_second(now).map_err(err)?;
        let values = db::Values::new()
            .set("data", Value::Object(row.data.clone()).to_string())
            .set("title", row.title.clone())
            .set("status", row.status.clone())
            .set("lock_version", row.lock_version + 1)
            .set("updated_at", now);
        let changed = db::table("tbtop_entries")
            .filter(col("id").eq(row.id) & col("lock_version").eq(row.lock_version))
            .update(values)
            .await
            .map_err(err)?;
        Ok(changed > 0)
    }

    async fn delete_entry(&self, id: i64) -> Result<(), StoreError> {
        db::table("tbtop_entries").filter(col("id").eq(id)).delete().await.map_err(err)?;
        Ok(())
    }

    async fn media(&self, ids: &[i64]) -> Result<Vec<MediaRow>, StoreError> {
        if ids.is_empty() {
            return Ok(Vec::new());
        }
        let rows: Vec<MediaRecord> = db::table("tbtop_media")
            .select(["id", "disk", "path", "mime", "alt", "width", "height", "sizes"])
            .filter(col("id").is_in(ids))
            .get()
            .await
            .map_err(err)?;
        Ok(rows.into_iter().map(MediaRow::from).collect())
    }

    async fn api_token(&self, id: i64) -> Result<Option<ApiTokenRow>, StoreError> {
        let row: Option<TokenRecord> = db::table("personal_access_tokens")
            .select(["id", "name", "tokenable_id", "token", "abilities", "expires_at", "last_used_at"])
            .filter(col("id").eq(id))
            .first()
            .await
            .map_err(err)?;
        Ok(row.map(|r| ApiTokenRow {
            id: r.id,
            name: r.name,
            tokenable_id: r.tokenable_id,
            token: r.token,
            abilities: r.abilities.and_then(|a| serde_json::from_value(a).ok()).unwrap_or_default(),
            expires_at: r.expires_at.map(|t| t.as_second()),
            last_used_at: r.last_used_at.map(|t| t.as_second()),
        }))
    }

    async fn insert_api_token(&self, row: &ApiTokenRow, now: i64) -> Result<i64, StoreError> {
        let now = Timestamp::from_second(now).map_err(err)?;
        let expires_at = row.expires_at.map(Timestamp::from_second).transpose().map_err(err)?;
        let values = db::Values::new()
            .set("tokenable_type", TOKENABLE_TYPE)
            .set("tokenable_id", row.tokenable_id.unwrap_or(0))
            .set("name", row.name.clone())
            .set("token", row.token.clone())
            .set("abilities", Value::from(row.abilities.clone()).to_string())
            .set("expires_at", expires_at)
            .set("created_at", now)
            .set("updated_at", now);
        db::table("personal_access_tokens").insert_get_id(values, "id").await.map_err(err)
    }

    async fn touch_api_token(&self, id: i64, now: i64) -> Result<(), StoreError> {
        let now = Timestamp::from_second(now).map_err(err)?;
        let values = db::Values::new().set("last_used_at", now);
        db::table("personal_access_tokens").filter(col("id").eq(id)).update(values).await.map_err(err)?;
        Ok(())
    }

    async fn redirects_from(&self, from: &str) -> Result<Vec<RedirectRow>, StoreError> {
        let rows: Vec<RedirectRecord> = db::table("tbtop_redirects")
            .select(REDIRECT_COLUMNS)
            .filter(col("from_path").eq(from))
            .order_by("id")
            .get()
            .await
            .map_err(err)?;
        Ok(rows.into_iter().map(RedirectRow::from).collect())
    }

    async fn redirect_by_id(&self, id: i64) -> Result<Option<RedirectRow>, StoreError> {
        let row: Option<RedirectRecord> = db::table("tbtop_redirects")
            .select(REDIRECT_COLUMNS)
            .filter(col("id").eq(id))
            .first()
            .await
            .map_err(err)?;
        Ok(row.map(RedirectRow::from))
    }

    async fn save_redirect(&self, row: &RedirectRow, now: i64) -> Result<i64, StoreError> {
        let now = Timestamp::from_second(now).map_err(err)?;
        let values = db::Values::new()
            .set("locale", row.locale.clone())
            .set("from_path", row.from_path.clone())
            .set("to_path", row.to_path.clone())
            .set("status_code", i64::from(row.status_code))
            .set("is_auto", row.is_auto)
            .set("updated_at", now);
        if row.id == 0 {
            return db::table("tbtop_redirects").insert_get_id(values.set("created_at", now), "id").await.map_err(err);
        }
        db::table("tbtop_redirects").filter(col("id").eq(row.id)).update(values).await.map_err(err)?;
        Ok(row.id)
    }

    async fn delete_redirect(&self, id: i64) -> Result<(), StoreError> {
        db::table("tbtop_redirects").filter(col("id").eq(id)).delete().await.map_err(err)?;
        Ok(())
    }

    async fn set_redirect_token(&self, id: i64, token: i64) -> Result<(), StoreError> {
        let values = db::Values::new().set("created_via_token_id", token);
        db::table("tbtop_redirects").filter(col("id").eq(id)).update(values).await.map_err(err)?;
        Ok(())
    }

    async fn redirects_page(
        &self,
        locale: Option<&str>,
        offset: u64,
        limit: u64,
    ) -> Result<(Vec<RedirectRow>, u64), StoreError> {
        let query = match locale {
            Some(locale) => db::table("tbtop_redirects").filter(col("locale").eq(locale)),
            None => db::table("tbtop_redirects"),
        };
        let total = query.count().await.map_err(err)?;
        let rows: Vec<RedirectRecord> = query
            .select(REDIRECT_COLUMNS)
            .order_by(col("id").desc())
            .offset(offset)
            .limit(limit)
            .get()
            .await
            .map_err(err)?;
        Ok((rows.into_iter().map(RedirectRow::from).collect(), total))
    }

    async fn record_not_found(&self, hit: &NotFoundHit, now: i64) -> Result<(), StoreError> {
        let now = Timestamp::from_second(now).map_err(err)?;
        let row = db::Values::new()
            .set("locale", hit.locale.clone())
            .set("path", hit.path.clone())
            .set("path_hash", path_hash(&hit.path))
            .set("hits", 1)
            .set("last_referer", hit.referer.clone())
            .set("last_user_agent", hit.user_agent.clone())
            .set("first_seen_at", now)
            .set("last_seen_at", now)
            .set("is_ignored", false)
            .set("created_at", now)
            .set("updated_at", now);
        // Qualified: postgres sees the target row and the excluded one, a bare `hits` is ambiguous.
        let updates = db::Values::new()
            .set("hits", col("tbtop_not_found_hits.hits") + 1)
            .set("last_seen_at", now)
            .set("last_referer", hit.referer.clone())
            .set("last_user_agent", hit.user_agent.clone())
            .set("updated_at", now);
        db::table(NOT_FOUND).upsert(row, ["locale", "path_hash"], updates).await.map_err(err)?;
        Ok(())
    }

    async fn not_found_hits(&self, filter: &NotFoundFilter) -> Result<(Vec<NotFoundRow>, u64), StoreError> {
        let mut query = db::table(NOT_FOUND);
        if let Some(ignored) = filter.ignored {
            query = query.filter(col("is_ignored").eq(ignored));
        }
        if let Some(min) = filter.min_hits {
            query = query.filter(col("hits").ge(min));
        }
        if let Some(since) = filter.since {
            query = query.filter(col("last_seen_at").ge(Timestamp::from_second(since).map_err(err)?));
        }
        if let Some(locale) = &filter.locale {
            query = query.filter(col("locale").eq(locale.clone()));
        }
        match filter.has_redirect {
            Some(true) => query = query.filter(redirect_exists()),
            Some(false) => query = query.filter(!redirect_exists()),
            None => {}
        }
        let total = query.count().await.map_err(err)?;
        let rows: Vec<NotFoundRecord> = query
            .select(NOT_FOUND_COLUMNS)
            .order_by(col("last_seen_at").desc())
            .order_by(col("id").desc())
            .offset(filter.offset)
            .limit(filter.limit)
            .get()
            .await
            .map_err(err)?;
        let mut rows: Vec<NotFoundRow> = rows.into_iter().map(NotFoundRow::from).collect();
        flag_redirects(&mut rows).await?;
        Ok((rows, total))
    }

    async fn not_found_hit(&self, id: i64) -> Result<Option<NotFoundRow>, StoreError> {
        let row: Option<NotFoundRecord> =
            db::table(NOT_FOUND).select(NOT_FOUND_COLUMNS).filter(col("id").eq(id)).first().await.map_err(err)?;
        let mut rows: Vec<NotFoundRow> = row.into_iter().map(NotFoundRow::from).collect();
        flag_redirects(&mut rows).await?;
        Ok(rows.pop())
    }

    async fn set_not_found_ignored(&self, ids: &[i64], ignored: bool) -> Result<Vec<i64>, StoreError> {
        if ids.is_empty() {
            return Ok(Vec::new());
        }
        let ids = ids.to_vec();
        let changing = db::table(NOT_FOUND).filter(col("id").is_in(ids) & col("is_ignored").eq(!ignored));
        let changed: Vec<(i64,)> = changing.clone().select(["id"]).get().await.map_err(err)?;
        let changed: Vec<i64> = changed.into_iter().map(|(id,)| id).collect();
        if !changed.is_empty() {
            let values = db::Values::new().set("is_ignored", ignored);
            db::table(NOT_FOUND).filter(col("id").is_in(changed.clone())).update(values).await.map_err(err)?;
        }
        Ok(changed)
    }

    async fn ignore_not_found_path(&self, locale: &str, path: &str) -> Result<(), StoreError> {
        let values = db::Values::new().set("is_ignored", true);
        db::table(NOT_FOUND)
            .filter(col("locale").eq(locale) & col("path_hash").eq(path_hash(path)))
            .update(values)
            .await
            .map_err(err)?;
        Ok(())
    }

    async fn delete_not_found(&self, ids: &[i64]) -> Result<u64, StoreError> {
        if ids.is_empty() {
            return Ok(0);
        }
        db::table(NOT_FOUND).filter(col("id").is_in(ids.to_vec())).delete().await.map_err(err)
    }

    async fn shared_blocks(&self) -> Result<Vec<SharedBlockRow>, StoreError> {
        let rows: Vec<SharedBlockRecord> =
            db::table(SHARED).select(SHARED_COLUMNS).order_by("name").order_by("id").get().await.map_err(err)?;
        Ok(rows.into_iter().map(SharedBlockRow::from).collect())
    }

    async fn shared_block(&self, id: i64) -> Result<Option<SharedBlockRow>, StoreError> {
        let row: Option<SharedBlockRecord> =
            db::table(SHARED).select(SHARED_COLUMNS).filter(col("id").eq(id)).first().await.map_err(err)?;
        Ok(row.map(SharedBlockRow::from))
    }

    async fn insert_shared_block(&self, row: &SharedBlockRow, now: i64) -> Result<i64, StoreError> {
        let now = Timestamp::from_second(now).map_err(err)?;
        let values = db::Values::new()
            .set("name", row.name.clone())
            .set("kind", row.kind.clone())
            .set("data", Value::Object(row.data.clone()).to_string())
            .set("lock_version", 0)
            .set("created_at", now)
            .set("updated_at", now);
        db::table(SHARED).insert_get_id(values, "id").await.map_err(err)
    }

    async fn update_shared_block(&self, row: &SharedBlockRow, now: i64) -> Result<bool, StoreError> {
        let now = Timestamp::from_second(now).map_err(err)?;
        let values = db::Values::new()
            .set("name", row.name.clone())
            .set("data", Value::Object(row.data.clone()).to_string())
            .set("lock_version", row.lock_version + 1)
            .set("updated_at", now);
        let changed = db::table(SHARED)
            .filter(col("id").eq(row.id) & col("lock_version").eq(row.lock_version))
            .update(values)
            .await
            .map_err(err)?;
        Ok(changed > 0)
    }

    async fn delete_shared_block(&self, id: i64) -> Result<(), StoreError> {
        db::table(SHARED).filter(col("id").eq(id)).delete().await.map_err(err)?;
        Ok(())
    }

    async fn admin_profile(&self, user_id: &str) -> Result<Option<ProfileRow>, StoreError> {
        let row: Option<ProfileRecord> = db::table(PROFILES)
            .select(["user_id", "is_owner", "locale", "display_name"])
            .filter(col("user_id").eq(user_id))
            .first()
            .await
            .map_err(err)?;
        Ok(row.map(|r| ProfileRow {
            user_id: r.user_id,
            is_owner: r.is_owner,
            locale: r.locale,
            display_name: r.display_name,
        }))
    }

    async fn grant_admin(&self, user_id: &str, now: i64) -> Result<Option<bool>, StoreError> {
        if self.admin_profile(user_id).await?.is_some() {
            return Ok(None);
        }
        let owner: Option<ProfileRecord> = db::table(PROFILES)
            .select(["user_id", "is_owner", "locale", "display_name"])
            .filter(col("is_owner").eq(true))
            .first()
            .await
            .map_err(err)?;
        let is_owner = owner.is_none();
        let now = Timestamp::from_second(now).map_err(err)?;
        let values = db::Values::new()
            .set("user_id", user_id)
            .set("is_owner", is_owner)
            .set("created_at", now)
            .set("updated_at", now);
        db::table(PROFILES).insert(values).await.map_err(err)?;
        Ok(Some(is_owner))
    }

    async fn revoke_admin(&self, user_id: &str) -> Result<u64, StoreError> {
        db::table(PROFILES)
            .filter(col("user_id").eq(user_id))
            .filter(col("is_owner").eq(false))
            .delete()
            .await
            .map_err(err)
    }

    async fn shared_placements(&self) -> Result<Vec<SharedPlacement>, StoreError> {
        // A scan, as PHP's fallback for drivers without JSON tables.
        let pages: Vec<ContentRecord> = db::table("tbtop_pages")
            .select(["id", "name", "content"])
            .order_by("sort_order")
            .order_by("id")
            .get()
            .await
            .map_err(err)?;
        let mut out = Vec::new();
        for page in pages {
            for shared in shared_refs(page.content.as_ref()) {
                out.push(SharedPlacement::Page { id: page.id, name: page.name.clone(), shared });
            }
        }
        for layout in self.layouts().await? {
            for shared in shared_refs(layout.content.as_ref()) {
                out.push(SharedPlacement::Layout { slot: layout.slot.clone(), shared });
            }
        }
        Ok(out)
    }

    async fn page_scan(&self) -> Result<Vec<PageScan>, StoreError> {
        let rows: Vec<ScanRecord> =
            db::table("tbtop_pages").select(["id", "type", "content"]).order_by("id").get().await.map_err(err)?;
        Ok(rows.into_iter().map(|r| PageScan { id: r.id, page_type: r.page_type, content: r.content }).collect())
    }

    async fn prune_not_found(&self, before: i64) -> Result<u64, StoreError> {
        let before = Timestamp::from_second(before).map_err(err)?;
        db::table(NOT_FOUND).filter(col("last_seen_at").lt(before)).delete().await.map_err(err)
    }

    async fn save_settings(&self, values: &[(String, String)]) -> Result<(), StoreError> {
        if values.is_empty() {
            return Ok(());
        }
        let rows: Vec<db::Values> = values
            .iter()
            .map(|(key, value)| db::Values::new().set("key", key.clone()).set("value", value.clone()))
            .collect();
        db::table("tbtop_settings").upsert(rows, ["key"], ["value"]).await.map_err(err)?;
        Ok(())
    }

    async fn insert_submission(&self, row: &SubmissionRow, now: i64) -> Result<i64, StoreError> {
        let now = Timestamp::from_second(now).map_err(err)?;
        let order: Vec<&String> = row.payload.keys().collect();
        let values = db::Values::new()
            .set("page_id", row.page_id)
            .set("block_id", row.block_id.clone())
            .set("kind", row.kind.clone())
            .set("locale", row.locale.clone())
            .set("payload", Value::Object(row.payload.clone()).to_string())
            .set("payload_order", serde_json::to_string(&order).map_err(err)?)
            .set("status", row.status.as_str())
            .set("lead_status", row.lead_status.as_str())
            .set("error", row.error.clone())
            .set("created_at", now)
            .set("updated_at", now);
        db::table("tbtop_form_submissions").insert_get_id(values, "id").await.map_err(err)
    }

    async fn submission(&self, id: i64) -> Result<Option<SubmissionRow>, StoreError> {
        let row: Option<SubmissionRecord> = db::table("tbtop_form_submissions")
            .select(SUBMISSION_COLUMNS)
            .filter(col("id").eq(id))
            .first()
            .await
            .map_err(err)?;
        Ok(row.map(SubmissionRow::from))
    }

    async fn update_submissions(
        &self,
        ids: &[i64],
        change: &SubmissionChange,
        only_from: Option<Claim>,
        now: i64,
    ) -> Result<u64, StoreError> {
        if ids.is_empty() {
            return Ok(0);
        }
        let now = Timestamp::from_second(now).map_err(err)?;
        let mut values = db::Values::new().set("updated_at", now);
        if let Some(status) = change.status {
            values = values.set("status", status.as_str());
        }
        if let Some(error) = &change.error {
            values = values.set("error", error.clone());
        }
        if let Some(lead) = change.lead_status {
            values = values.set("lead_status", lead.as_str());
        }
        if change.handled {
            values = values.set("handled_at", now);
        }
        let mut query = db::table("tbtop_form_submissions").filter(col("id").is_in(ids));
        if let Some(claim) = only_from {
            query = query.filter(col("status").eq(claim.status.as_str()));
            if let Some(before) = claim.updated_before {
                query = query.filter(col("updated_at").lt(Timestamp::from_second(before).map_err(err)?));
            }
        }
        query.update(values).await.map_err(err)
    }

    async fn delete_submissions(&self, ids: &[i64]) -> Result<u64, StoreError> {
        if ids.is_empty() {
            return Ok(0);
        }
        db::table("tbtop_form_submissions").filter(col("id").is_in(ids)).delete().await.map_err(err)
    }

    async fn insert_notification_log(&self, row: &NotificationLogRow, now: i64) -> Result<i64, StoreError> {
        let now = Timestamp::from_second(now).map_err(err)?;
        let values = db::Values::new()
            .set("type", row.notification_type.clone())
            .set("channel", row.channel.clone())
            .set("audience", row.audience.clone())
            .set("recipient", row.recipient.clone())
            .set("locale", row.locale.clone())
            .set("status", row.status.clone())
            .set("error", row.error.clone())
            .set("created_at", now)
            .set("updated_at", now);
        db::table("tbtop_notification_log").insert_get_id(values, "id").await.map_err(err)
    }

    async fn finish_notification_log(&self, id: i64, error: Option<&str>, now: i64) -> Result<(), StoreError> {
        let now = Timestamp::from_second(now).map_err(err)?;
        let values = db::Values::new()
            .set("status", if error.is_some() { "failed" } else { "sent" })
            .set("error", error.map(str::to_string))
            .set("sent_at", error.is_none().then_some(now))
            .set("updated_at", now);
        db::table("tbtop_notification_log").filter(col("id").eq(id)).update(values).await.map_err(err)?;
        Ok(())
    }

    async fn push_bell(&self, row: &BellRow, now: i64) -> Result<(), StoreError> {
        let now = Timestamp::from_second(now).map_err(err)?;
        let values = db::Values::new()
            .set("id", row.id.clone())
            .set("user_id", row.user_id.clone())
            .set("title", row.title.clone())
            .set("body", row.body.clone())
            .set("actions", row.actions.to_string())
            .set("created_at", now)
            .set("updated_at", now);
        db::table("tbtop_bell_notifications").insert(values).await.map_err(err)?;
        Ok(())
    }

    async fn bells(&self, user: Option<&str>, limit: u64) -> Result<Vec<BellRow>, StoreError> {
        let rows: Vec<BellRecord> = db::table("tbtop_bell_notifications")
            .select(["id", "user_id", "title", "body", "actions", "read_at", "created_at"])
            .filter(seen_by(user, None))
            .order_by(col("created_at").desc())
            .limit(limit)
            .get()
            .await
            .map_err(err)?;
        Ok(rows.into_iter().map(BellRow::from).collect())
    }

    async fn read_bells(&self, user: Option<&str>, id: Option<&str>, now: i64) -> Result<(), StoreError> {
        let now = Timestamp::from_second(now).map_err(err)?;
        db::table("tbtop_bell_notifications")
            .filter(seen_by(user, id) & col("read_at").is_null())
            .update(db::Values::new().set("read_at", now))
            .await
            .map_err(err)?;
        Ok(())
    }

    async fn delete_bells(&self, user: Option<&str>, id: Option<&str>) -> Result<(), StoreError> {
        db::table("tbtop_bell_notifications").filter(seen_by(user, id)).delete().await.map_err(err)?;
        Ok(())
    }
}
