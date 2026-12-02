//! The cms admin pages on tbtop-admin. Spike: the pages table only.
//!
//! tbtop-admin takes one `QueryDriver` per panel, so [`CmsDriver`] answers the cms sources
//! itself (on `SqlDriver`) and hands every other source to the host's driver.

use std::sync::Arc;

use serde_json::{Map, Value};
use tbtop_admin::prelude::*;
use tbtop_admin::server::driver::Aggregate;
use tbtop_admin::server::{SqlDriver, SqlSource};

/// The pages table's source name.
pub const PAGES_SOURCE: &str = "cms_pages";

/// Translatable columns shown as text in the default locale.
const LOCALIZED: [&str; 2] = ["name", "title"];

/// What the pages table sends. `SqlSource::columns` only validates names, `SqlDriver` still
/// selects `*`, so the driver drops the rest (block content would otherwise ship to the
/// browser on every table load).
const PAGE_COLUMNS: [&str; 6] = ["id", "name", "title", "type", "status", "updated_at"];

pub struct CmsDriver {
    cms: SqlDriver,
    host: Option<Arc<dyn QueryDriver>>,
    locale: String,
}

impl CmsDriver {
    /// `locale`: which translation the admin tables show.
    pub fn new(locale: impl Into<String>, host: Option<Arc<dyn QueryDriver>>) -> Self {
        let pages = SqlSource::table("tbtop_pages").columns(PAGE_COLUMNS);
        Self { cms: SqlDriver::new().source(PAGES_SOURCE, pages), host, locale: locale.into() }
    }

    fn route(&self, source: &str) -> Result<&dyn QueryDriver, DriverError> {
        if source == PAGES_SOURCE {
            return Ok(&self.cms);
        }
        self.host.as_deref().ok_or_else(|| DriverError::Unsupported(format!("no driver for source `{source}`")))
    }

    fn localize(&self, row: &mut Map<String, Value>) {
        for column in LOCALIZED {
            let Some(Value::String(raw)) = row.get(column) else { continue };
            let Ok(Value::Object(map)) = serde_json::from_str::<Value>(raw) else { continue };
            let text = map.get(&self.locale).or_else(|| map.values().next()).cloned().unwrap_or(Value::Null);
            row.insert(column.to_string(), text);
        }
    }
}

#[async_trait]
impl QueryDriver for CmsDriver {
    async fn query(&self, source: &str, query: &TableQuery) -> Result<QueryResult, DriverError> {
        let mut result = self.route(source)?.query(source, query).await?;
        if source == PAGES_SOURCE {
            for row in &mut result.rows {
                row.retain(|k, _| PAGE_COLUMNS.contains(&k.as_str()));
                self.localize(row);
            }
        }
        Ok(result)
    }

    async fn count(&self, source: &str, query: &TableQuery) -> Result<usize, DriverError> {
        self.route(source)?.count(source, query).await
    }

    async fn update_row(&self, source: &str, id: &Value, patch: &Map<String, Value>) -> Result<(), DriverError> {
        self.route(source)?.update_row(source, id, patch).await
    }

    async fn aggregate(
        &self,
        source: &str,
        query: &TableQuery,
        func: Aggregate,
        field: &str,
    ) -> Result<Value, DriverError> {
        self.route(source)?.aggregate(source, query, func, field).await
    }
}

/// `/admin/cms/pages`: every page with its type and status.
pub struct PagesIndexPage;

#[async_trait]
impl Page for PagesIndexPage {
    fn path(&self) -> &str {
        "cms/pages"
    }

    fn title(&self) -> &str {
        "Pages"
    }

    fn nav_group(&self) -> Option<&str> {
        Some("Content")
    }

    fn icon(&self) -> Option<&str> {
        Some("file-text")
    }

    async fn structure(&self, s: &S) -> Result<Node, AdminError> {
        let table = s
            .table(PAGES_SOURCE)
            .columns([
                Column::new("id").label("ID"),
                Column::new("name").label("Name").kind("text").sortable(),
                Column::new("type").label("Type").kind("text"),
                Column::new("status").label("Status").badge([
                    ("published", BadgeSpec::new("Published", Color::Success)),
                    ("draft", BadgeSpec::new("Draft", Color::Warning)),
                ]),
                Column::new("updated_at").label("Updated").date("yyyy-MM-dd HH:mm"),
            ])
            .searchable(["name", "title"])
            .default_sort("id", SortDir::Desc)
            .tabs([
                Tab::new("all").label("All").count(),
                Tab::new("published").label("Published").where_eq("status", "published").count(),
                Tab::new("draft").label("Drafts").where_eq("status", "draft").count(),
            ]);
        Ok(s.stack((s.heading("Pages"), table)))
    }
}
