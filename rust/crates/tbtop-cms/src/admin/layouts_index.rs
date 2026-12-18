//! `/admin/cms/layouts`: the registered layouts as a table (which pages they wrap, how many
//! block areas, the last save); a row opens the layout. A port of PHP `LayoutPage`
//! (Rust layouts have no description).

use crate::admin::{tr, ui_locale};
use std::sync::Arc;

use laravel::time::Timestamp;
use serde_json::{Map, Value, json};
use tbtop_admin::prelude::*;

use super::LayoutEditPage;
use super::layouts::{areas, wrapped_types};
use crate::site::Site;
use crate::store::LayoutRow;

const TABLE: &str = "layouts";

pub struct LayoutsPage {
    pub(in crate::admin) site: Site,
}

impl LayoutsPage {
    /// One row per registered layout, in registration order.
    async fn rows(&self, s: &S) -> Result<Vec<Map<String, Value>>, AdminError> {
        let stored = self.site.store.layouts().await.map_err(AdminError::internal)?;
        let layouts = &self.site.registries.layouts;
        let mut rows = Vec::new();
        for (index, key) in layouts.keys().into_iter().enumerate() {
            let Some(layout) = layouts.get(&key) else { continue };
            let row = json!({
                "id": index + 1,
                "layout_key": key,
                "label": layout.label(),
                "used_by": self.used_by(s, &key),
                "areas": areas(layout.as_ref()).len(),
                "updated_at": updated_at(&stored, &key),
            });
            rows.extend(row.as_object().cloned());
        }
        Ok(rows)
    }

    fn used_by(&self, s: &S, key: &str) -> String {
        let ui = ui_locale(s);
        if key == "shell" {
            return tr(ui, "layout.used_by_all");
        }
        let types = wrapped_types(&self.site, key);
        match types.is_empty() {
            true => tr(ui, "layout.rust.no_page_type_uses_it"),
            false => types.join(", "),
        }
    }
}

/// The last save of a layout's own values or any of its areas (`{key}` and `{key}.{area}`).
fn updated_at(stored: &[LayoutRow], key: &str) -> Option<String> {
    let area_prefix = format!("{key}.");
    stored
        .iter()
        .filter(|row| row.slot == key || row.slot.starts_with(&area_prefix))
        .filter_map(|row| row.updated_at)
        .max()
        .and_then(|at| Timestamp::from_second(at).ok())
        .map(|at| at.to_string())
}

#[async_trait]
impl Page for LayoutsPage {
    fn path(&self) -> &str {
        "cms/layouts"
    }

    fn title(&self) -> &str {
        "Layouts"
    }

    fn nav_group(&self) -> Option<&str> {
        Some("Design")
    }

    fn icon(&self) -> Option<&str> {
        Some("panels-top-left")
    }

    fn nav_sort(&self) -> i32 {
        40
    }

    async fn structure(&self, s: &S) -> Result<Node, AdminError> {
        let ui = ui_locale(s);
        let ctx = s.ctx.clone();
        let edit_url = move |row: &Map<String, Value>| {
            let key = row.get("layout_key").and_then(Value::as_str).unwrap_or_default();
            LayoutEditPage::url(&ctx, &[("layout", &key)]).map_or(Value::Null, Value::String)
        };
        let driver = InMemoryDriver::new().with_table(TABLE, self.rows(s).await?);
        let table = s
            .table(TABLE)
            .driver(Arc::new(driver))
            .columns([
                Column::new("label").label(tr(ui, "layout.columns.layout")).emphasized(),
                Column::new("used_by").label(tr(ui, "layout.columns.used_by")).wrap(),
                Column::new("areas").label(tr(ui, "layout.rust.areas")),
                Column::new("updated_at").label(tr(ui, "layout.columns.updated")).datetime("Y-m-d H:i").muted(),
            ])
            .record_url(edit_url);
        Ok(s.stack((s.display_text(tr(ui, "layout.rust.what_wraps_a_page_filled")).variant(TextVariant::Muted), table)))
    }
}
