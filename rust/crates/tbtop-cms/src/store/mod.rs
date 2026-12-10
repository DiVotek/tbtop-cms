//! What the cms reads from and writes to the database, behind a trait: [`SqlStore`] runs on
//! Laravel for Rust's query builder, [`MemoryStore`] holds rows from a fixture.

pub mod golden;
mod memory;
mod rows;
mod sql;

use std::collections::HashMap;

use async_trait::async_trait;
use serde_json::Value;

pub use memory::MemoryStore;
pub use rows::{
    ApiTokenRow, BellRow, EntryRow, LanguageRow, LayoutRow, LayoutWrite, LeadStatus, MediaRow, NotFoundFilter,
    NotFoundHit, NotFoundRow, NotificationLogRow, PageRow, PageScan, ProfileRow, RedirectRow, SharedBlockRow,
    SharedPlacement, SlugRow, SubmissionRow, SubmissionStatus, shared_ref, shared_refs,
};
pub use sql::SqlStore;

#[derive(Debug, thiserror::Error)]
#[error("cms store: {0}")]
pub struct StoreError(pub String);

/// What the page editor writes back: translatable columns as locale maps, the rest as
/// stored.
#[derive(Clone, Debug, Default)]
pub struct PageChanges {
    pub name: Value,
    pub title: Value,
    pub heading: Value,
    pub summary: Value,
    pub status: String,
    pub fields: Value,
    pub seo: Value,
    /// The block envelope list (`{id, kind, active, sort, data}`).
    pub content: Value,
    /// The page image's media id; `None` clears it.
    pub image: Option<String>,
}

#[async_trait]
pub trait ContentStore: Send + Sync {
    /// Languages ordered by `sort_order`, then id; soft-deleted ones left out.
    async fn languages(&self) -> Result<Vec<LanguageRow>, StoreError>;
    /// Adds `row` unless a language with its locale exists; `true` when it was added.
    async fn insert_language(&self, row: &LanguageRow, sort_order: i64, now: i64) -> Result<bool, StoreError>;
    async fn page_id_by_path(&self, locale: &str, path: &str) -> Result<Option<i64>, StoreError>;
    async fn page(&self, id: i64) -> Result<Option<PageRow>, StoreError>;
    /// The pages among `ids` that exist, in any order.
    async fn pages(&self, ids: &[i64]) -> Result<Vec<PageRow>, StoreError>;
    /// Pages whose name contains `term` (any locale, blank = all), by `sort_order` then id.
    async fn search_pages(&self, term: &str, limit: u64) -> Result<Vec<PageRow>, StoreError>;
    /// A page's children by `sort_order`, then id.
    async fn children(&self, parent_id: i64) -> Result<Vec<PageRow>, StoreError>;
    /// Live, indexable pages at `now`, by id: what the sitemap and llms.txt list.
    async fn indexable_pages(&self, now: i64) -> Result<Vec<PageRow>, StoreError>;
    async fn page_by_system_key(&self, key: &str) -> Result<Option<PageRow>, StoreError>;
    /// `page_id → path` in one locale.
    async fn paths(&self, locale: &str, ids: &[i64]) -> Result<HashMap<i64, String>, StoreError>;
    /// The redirect from `from` in `locale`; `None` locale matches the any-locale rows only.
    async fn redirect(&self, from: &str, locale: Option<&str>) -> Result<Option<RedirectRow>, StoreError>;
    async fn layouts(&self) -> Result<Vec<LayoutRow>, StoreError>;
    /// Upserts the `tbtop_layouts` row of `slot` with `write`; the other column stays.
    async fn save_layout(&self, slot: &str, write: LayoutWrite, now: i64) -> Result<(), StoreError>;
    /// `tbtop_settings` as `(key, raw JSON value)`, in id order.
    async fn settings(&self) -> Result<Vec<(String, Option<String>)>, StoreError>;
    /// Writes the editor's changes; `updated_at` becomes `now` (Unix seconds).
    async fn save_page(&self, id: i64, changes: &PageChanges, now: i64) -> Result<(), StoreError>;
    /// The slug rows of `page_ids`, every locale.
    async fn slugs(&self, page_ids: &[i64]) -> Result<Vec<SlugRow>, StoreError>;
    /// Writes a page's slug in one locale: the row with its `(page_id, locale)` or a new one.
    async fn save_slug(&self, row: &SlugRow, now: i64) -> Result<(), StoreError>;
    /// Inserts `row` (its `id` is ignored) at `now`; returns the new id.
    async fn insert_page(&self, row: &PageRow, now: i64) -> Result<i64, StoreError>;
    /// Writes every column of `row` but `id`, `type`, `is_system`, `system_key` and
    /// `created_at`; `updated_at` becomes `now`.
    async fn update_page(&self, row: &PageRow, now: i64) -> Result<(), StoreError>;
    /// Soft-deletes the page and drops its slugs.
    async fn delete_page(&self, id: i64, now: i64) -> Result<(), StoreError>;
    /// A collection's entries by `sort_order`, then id; drafts only with `drafts`.
    async fn entries(&self, collection: &str, drafts: bool) -> Result<Vec<EntryRow>, StoreError>;
    async fn entry(&self, id: i64) -> Result<Option<EntryRow>, StoreError>;
    /// The first `limit` entries of a collection whose title contains `term`, drafts included.
    async fn search_entries(&self, collection: &str, term: &str, limit: u64) -> Result<Vec<EntryRow>, StoreError>;
    /// Inserts `row` (its `id` is ignored) last in its collection; returns the new id.
    async fn insert_entry(&self, row: &EntryRow, now: i64) -> Result<i64, StoreError>;
    /// Writes `data`, `title` and `status` when the stored `lock_version` is the row's, and
    /// bumps it; `false` when another save came first.
    async fn update_entry(&self, row: &EntryRow, now: i64) -> Result<bool, StoreError>;
    async fn delete_entry(&self, id: i64) -> Result<(), StoreError>;
    /// The media rows among `ids` that exist, in any order.
    async fn media(&self, ids: &[i64]) -> Result<Vec<MediaRow>, StoreError>;
    async fn api_token(&self, id: i64) -> Result<Option<ApiTokenRow>, StoreError>;
    /// Stores a new token (its `id` is ignored); returns the new id.
    async fn insert_api_token(&self, row: &ApiTokenRow, now: i64) -> Result<i64, StoreError>;
    /// Stamps `last_used_at`.
    async fn touch_api_token(&self, id: i64, now: i64) -> Result<(), StoreError>;
    /// Every redirect from `from`, in any locale.
    async fn redirects_from(&self, from: &str) -> Result<Vec<RedirectRow>, StoreError>;
    async fn redirect_by_id(&self, id: i64) -> Result<Option<RedirectRow>, StoreError>;
    /// Inserts `row` (id 0) or updates the row with its id; returns the id.
    async fn save_redirect(&self, row: &RedirectRow, now: i64) -> Result<i64, StoreError>;
    async fn delete_redirect(&self, id: i64) -> Result<(), StoreError>;
    /// Marks the redirect as created by API token `token`.
    async fn set_redirect_token(&self, id: i64, token: i64) -> Result<(), StoreError>;
    /// Redirects newest first, in `locale` alone when given; with the total.
    async fn redirects_page(
        &self,
        locale: Option<&str>,
        offset: u64,
        limit: u64,
    ) -> Result<(Vec<RedirectRow>, u64), StoreError>;
    /// Counts a miss: a new row, or one more hit (and the last referer and user agent) on the
    /// row for its locale and path.
    async fn record_not_found(&self, hit: &NotFoundHit, now: i64) -> Result<(), StoreError>;
    /// The 404 rows `filter` takes, newest first, with the total.
    async fn not_found_hits(&self, filter: &NotFoundFilter) -> Result<(Vec<NotFoundRow>, u64), StoreError>;
    async fn not_found_hit(&self, id: i64) -> Result<Option<NotFoundRow>, StoreError>;
    /// Sets `is_ignored` on the rows among `ids`; returns the ids that changed.
    async fn set_not_found_ignored(&self, ids: &[i64], ignored: bool) -> Result<Vec<i64>, StoreError>;
    /// Ignores the row of `locale` (empty for none) and `path`, if there is one.
    async fn ignore_not_found_path(&self, locale: &str, path: &str) -> Result<(), StoreError>;
    async fn delete_not_found(&self, ids: &[i64]) -> Result<u64, StoreError>;
    /// Deletes the rows last seen before `before`; returns how many.
    async fn prune_not_found(&self, before: i64) -> Result<u64, StoreError>;
    /// Every shared block, by name.
    async fn shared_blocks(&self) -> Result<Vec<SharedBlockRow>, StoreError>;
    async fn shared_block(&self, id: i64) -> Result<Option<SharedBlockRow>, StoreError>;
    /// Stores a new shared block (its `id` is ignored); returns the new id.
    async fn insert_shared_block(&self, row: &SharedBlockRow, now: i64) -> Result<i64, StoreError>;
    /// Writes `row` when its `lock_version` is the stored one, bumping it; `false` when
    /// another save came first.
    async fn update_shared_block(&self, row: &SharedBlockRow, now: i64) -> Result<bool, StoreError>;
    async fn delete_shared_block(&self, id: i64) -> Result<(), StoreError>;
    /// Every placement of a shared block in a page (soft-deleted too) or a layout.
    async fn shared_placements(&self) -> Result<Vec<SharedPlacement>, StoreError>;
    async fn admin_profile(&self, user_id: &str) -> Result<Option<ProfileRow>, StoreError>;
    /// Adds the user's profile row unless it exists; the first row is the owner. `None` when
    /// it existed, else whether the new row is the owner.
    async fn grant_admin(&self, user_id: &str, now: i64) -> Result<Option<bool>, StoreError>;
    /// Deletes the user's row unless it is the owner's; the rows deleted.
    async fn revoke_admin(&self, user_id: &str) -> Result<u64, StoreError>;
    /// Every page (soft-deleted too) with its type and blocks, by id: what health checks scan.
    async fn page_scan(&self) -> Result<Vec<PageScan>, StoreError>;
    /// Upserts settings: `(key, raw JSON value)`.
    async fn save_settings(&self, values: &[(String, String)]) -> Result<(), StoreError>;
    /// Stores a form submission (its `id` is ignored) at `now`; returns the new id.
    async fn insert_submission(&self, row: &SubmissionRow, now: i64) -> Result<i64, StoreError>;
    async fn submission(&self, id: i64) -> Result<Option<SubmissionRow>, StoreError>;
    /// Applies `change` to the submissions among `ids` that `only_from` takes (any row when
    /// `None`); returns how many changed. A claim is `only_from: Some(Pending.into())`.
    async fn update_submissions(
        &self,
        ids: &[i64],
        change: &SubmissionChange,
        only_from: Option<Claim>,
        now: i64,
    ) -> Result<u64, StoreError>;
    async fn delete_submissions(&self, ids: &[i64]) -> Result<u64, StoreError>;
    /// Opens a delivery's log row (its `id` is ignored); returns the new id.
    async fn insert_notification_log(&self, row: &NotificationLogRow, now: i64) -> Result<i64, StoreError>;
    /// Closes a delivery's log row: `sent` (with `sent_at`) or `failed` with the error.
    async fn finish_notification_log(&self, id: i64, error: Option<&str>, now: i64) -> Result<(), StoreError>;
    async fn push_bell(&self, row: &BellRow, now: i64) -> Result<(), StoreError>;
    /// The bell entries `user` sees (theirs and the panel-wide ones), newest first.
    async fn bells(&self, user: Option<&str>, limit: u64) -> Result<Vec<BellRow>, StoreError>;
    /// Marks one entry (or, with `id` `None`, every entry) `user` sees as read.
    async fn read_bells(&self, user: Option<&str>, id: Option<&str>, now: i64) -> Result<(), StoreError>;
    /// Deletes one entry (or every entry) `user` sees.
    async fn delete_bells(&self, user: Option<&str>, id: Option<&str>) -> Result<(), StoreError>;
}

/// Which submissions an update takes: those in `status`, and with `updated_before`, only
/// those untouched since then (a stale claim, as PHP `SubmissionClaim::take`).
#[derive(Clone, Copy, Debug, PartialEq, Eq)]
pub struct Claim {
    pub status: SubmissionStatus,
    pub updated_before: Option<i64>,
}

impl Claim {
    pub(crate) fn takes(&self, row: &SubmissionRow) -> bool {
        row.status == self.status
            && self.updated_before.is_none_or(|before| row.updated_at.is_some_and(|at| at < before))
    }
}

impl From<SubmissionStatus> for Claim {
    fn from(status: SubmissionStatus) -> Self {
        Self { status, updated_before: None }
    }
}

/// The columns a submission update writes; `None` leaves a column as it is.
#[derive(Clone, Debug, Default)]
pub struct SubmissionChange {
    pub status: Option<SubmissionStatus>,
    /// `Some(None)` clears the error.
    pub error: Option<Option<String>>,
    pub lead_status: Option<LeadStatus>,
    /// Sets `handled_at` to `now`.
    pub handled: bool,
}
