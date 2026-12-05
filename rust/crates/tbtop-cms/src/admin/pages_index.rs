use crate::admin::{tr, ui_locale};
use serde_json::Value;
use tbtop_admin::prelude::*;

use super::PAGES_SOURCE;
use super::page_edit::PageEditPage;

/// `/admin/cms/pages`: every page with its type and status; a row opens its editor.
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
        let ui = ui_locale(s);
        let ctx = s.ctx.clone();
        let edit_url = move |row: &serde_json::Map<String, Value>| {
            let id = row.get("id").map(ToString::to_string).unwrap_or_default();
            PageEditPage::url(&ctx, &[("page", &id)]).map_or(Value::Null, Value::String)
        };
        let table = s
            .table(PAGES_SOURCE)
            .source(super::driver::source("tbtop_pages"))
            .driver(super::driver::sql())
            .columns([
                Column::new("id").label("ID"),
                Column::new("name").label(tr(ui, "pages.fields.name")).translatable().sortable(),
                Column::new("type").label(tr(ui, "pages.columns.type")).kind("text"),
                Column::new("status").label(tr(ui, "pages.columns.status")).badge([
                    ("published", BadgeSpec::new(tr(ui, "pages.status.published"), Color::Success)),
                    ("draft", BadgeSpec::new(tr(ui, "pages.status.draft"), Color::Warning)),
                ]),
                Column::new("updated_at").label(tr(ui, "pages.columns.updated")).datetime("Y-m-d H:i"),
            ])
            .searchable(["name", "title"])
            .default_sort("id", SortDir::Desc)
            .record_url(edit_url)
            .tabs([
                Tab::new("all").label(tr(ui, "pages.tabs.all")).count(),
                Tab::new("published").label(tr(ui, "pages.status.published")).where_eq("status", "published").count(),
                Tab::new("draft").label(tr(ui, "pages.rust.drafts")).where_eq("status", "draft").count(),
            ]);
        Ok(s.stack((table,)))
    }
}
