//! The cms tables read the cms tables through their own drivers (`TableBuilder::driver`),
//! whatever driver the host's panel has: `SqlDriver` for pages and redirects, and
//! [`SubmissionsDriver`] on it, which adds each submission's page name.

use std::sync::Arc;

use serde_json::{Map, Value};
use tbtop_admin::prelude::*;
use tbtop_admin::server::driver::Aggregate;
use tbtop_admin::server::{SqlDriver, TablePlan, TableSource};

use crate::site::Site;

/// The pages table's name.
pub const PAGES_SOURCE: &str = "cms_pages";

/// A `SqlDriver` over the cms's own tables.
pub(crate) fn sql() -> Arc<dyn QueryDriver> {
    Arc::new(SqlDriver::new())
}

/// The database table behind a cms table.
pub(crate) fn source(table: &str) -> TableSource {
    TableSource::named(table)
}

/// The submissions inbox: `SqlDriver`, plus a `page` cell with the page's name in the
/// admin's locale (`Deleted page` once it is gone), as PHP's inbox shows it.
pub(crate) struct SubmissionsDriver {
    sql: SqlDriver,
    site: Site,
    locale: String,
}

impl SubmissionsDriver {
    pub(crate) fn new(site: &Site, locale: impl Into<String>) -> Self {
        Self { sql: SqlDriver::new(), site: site.clone(), locale: locale.into() }
    }

    async fn page_names(&self, rows: &mut [Map<String, Value>]) -> Result<(), DriverError> {
        let ids: Vec<i64> = rows.iter().filter_map(|r| r.get("page_id").and_then(Value::as_i64)).collect();
        let pages = self.site.store.pages(&ids).await.map_err(DriverError::backend)?;
        for row in rows {
            let page_id = row.get("page_id").and_then(Value::as_i64);
            let name = match page_id.and_then(|id| pages.iter().find(|p| p.id == id)) {
                Some(page) => page.name_in(&self.locale).unwrap_or_else(|| {
                    crate::lang::t_with(
                        &self.locale,
                        "form-submissions.values.page_number",
                        &[("id", &page.id.to_string())],
                    )
                }),
                None => crate::lang::t(&self.locale, "common.rust.deleted_page"),
            };
            row.insert("page".into(), Value::from(name));
        }
        Ok(())
    }
}

#[async_trait]
impl QueryDriver for SubmissionsDriver {
    async fn query(&self, source: &TableSource, query: &TableQuery) -> Result<QueryResult, DriverError> {
        let mut result = self.sql.query(source, query).await?;
        self.page_names(&mut result.rows).await?;
        Ok(result)
    }

    async fn count(&self, source: &TableSource, query: &TableQuery) -> Result<usize, DriverError> {
        self.sql.count(source, query).await
    }

    async fn update_row(
        &self,
        source: &TableSource,
        id: &Value,
        patch: &Map<String, Value>,
    ) -> Result<(), DriverError> {
        self.sql.update_row(source, id, patch).await
    }

    async fn aggregate(
        &self,
        source: &TableSource,
        query: &TableQuery,
        func: Aggregate,
        field: &str,
    ) -> Result<Value, DriverError> {
        self.sql.aggregate(source, query, func, field).await
    }

    async fn check(&self, source: &TableSource, plan: &TablePlan) -> Result<(), DriverError> {
        self.sql.check(source, plan).await
    }

    async fn reorder(&self, source: &TableSource, column: &str, ordered_ids: &[Value]) -> Result<(), DriverError> {
        self.sql.reorder(source, column, ordered_ids).await
    }

    fn key_name(&self) -> &str {
        QueryDriver::key_name(&self.sql)
    }
}
