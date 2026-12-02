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
pub use rows::{LanguageRow, LayoutRow, LeadStatus, PageRow, RedirectRow, SlugRow, SubmissionRow, SubmissionStatus};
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
}

#[async_trait]
pub trait ContentStore: Send + Sync {
    /// Languages ordered by `sort_order`, then id; soft-deleted ones left out.
    async fn languages(&self) -> Result<Vec<LanguageRow>, StoreError>;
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
    /// `tbtop_settings` as `(key, raw JSON value)`, in id order.
    async fn settings(&self) -> Result<Vec<(String, Option<String>)>, StoreError>;
    /// Writes the editor's changes; `updated_at` becomes `now` (Unix seconds).
    async fn save_page(&self, id: i64, changes: &PageChanges, now: i64) -> Result<(), StoreError>;
    /// Every redirect from `from`, in any locale.
    async fn redirects_from(&self, from: &str) -> Result<Vec<RedirectRow>, StoreError>;
    async fn redirect_by_id(&self, id: i64) -> Result<Option<RedirectRow>, StoreError>;
    /// Inserts `row` (id 0) or updates the row with its id; returns the id.
    async fn save_redirect(&self, row: &RedirectRow, now: i64) -> Result<i64, StoreError>;
    async fn delete_redirect(&self, id: i64) -> Result<(), StoreError>;
    /// Upserts settings: `(key, raw JSON value)`.
    async fn save_settings(&self, values: &[(String, String)]) -> Result<(), StoreError>;
    /// Stores a form submission (its `id` is ignored) at `now`; returns the new id.
    async fn insert_submission(&self, row: &SubmissionRow, now: i64) -> Result<i64, StoreError>;
    async fn submission(&self, id: i64) -> Result<Option<SubmissionRow>, StoreError>;
    /// Applies `change` to the submissions among `ids` whose status is `only_from` (any status
    /// when `None`); returns how many changed. A claim is `only_from: Some(Pending)`.
    async fn update_submissions(
        &self,
        ids: &[i64],
        change: &SubmissionChange,
        only_from: Option<SubmissionStatus>,
        now: i64,
    ) -> Result<u64, StoreError>;
    async fn delete_submissions(&self, ids: &[i64]) -> Result<u64, StoreError>;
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
