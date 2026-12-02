//! tbtop-admin takes one `QueryDriver` per panel, so [`CmsDriver`] answers the cms sources
//! itself (on `SqlDriver`) and hands every other source to the host's driver.

use std::sync::Arc;

use serde_json::{Map, Value};
use tbtop_admin::prelude::*;
use tbtop_admin::server::driver::Aggregate;
use tbtop_admin::server::{SqlDriver, SqlSource};

use super::redirects::REDIRECTS_SOURCE;

/// The pages table's source name.
pub const PAGES_SOURCE: &str = "cms_pages";

/// Translatable columns shown as text in the default locale.
const LOCALIZED: [&str; 2] = ["name", "title"];

/// What the pages table sends. `SqlSource::columns` only validates names, `SqlDriver` still
/// selects `*`, so the driver drops the rest (block content would otherwise ship to the
/// browser on every table load).
const PAGE_COLUMNS: [&str; 6] = ["id", "name", "title", "type", "status", "updated_at"];

const REDIRECT_COLUMNS: [&str; 6] = ["id", "from_path", "to_path", "locale", "status_code", "is_auto"];

pub struct CmsDriver {
    cms: SqlDriver,
    host: Option<Arc<dyn QueryDriver>>,
    locale: String,
}

impl CmsDriver {
    /// `locale`: which translation the admin tables show; `host`: the app's own driver.
    pub fn new(locale: impl Into<String>, host: Option<Arc<dyn QueryDriver>>) -> Self {
        let pages = SqlSource::table("tbtop_pages").columns(PAGE_COLUMNS);
        let redirects = SqlSource::table("tbtop_redirects").columns(REDIRECT_COLUMNS);
        let cms = SqlDriver::new().source(PAGES_SOURCE, pages).source(REDIRECTS_SOURCE, redirects);
        Self { cms, host, locale: locale.into() }
    }

    fn route(&self, source: &str) -> Result<&dyn QueryDriver, DriverError> {
        if source == PAGES_SOURCE || source == REDIRECTS_SOURCE {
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
        if source == REDIRECTS_SOURCE {
            result.rows.iter_mut().for_each(redirect_labels);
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

/// The cell text PHP's formatters give: `/` for the home page, "All locales", "301 Permanent".
fn redirect_labels(row: &mut Map<String, Value>) {
    row.retain(|k, _| REDIRECT_COLUMNS.contains(&k.as_str()));
    if row.get("to_path").and_then(Value::as_str).is_some_and(str::is_empty) {
        row.insert("to_path".into(), Value::from("/"));
    }
    if row.get("locale").is_none_or(|v| v.is_null() || v == "") {
        row.insert("locale".into(), Value::from("All locales"));
    }
    let status = match row.get("status_code").and_then(Value::as_i64) {
        Some(301) => "301 Permanent".to_string(),
        Some(302) => "302 Temporary".to_string(),
        other => other.map(|c| c.to_string()).unwrap_or_default(),
    };
    row.insert("status_code".into(), Value::from(status));
}
