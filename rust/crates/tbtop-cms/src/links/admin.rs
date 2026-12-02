//! The link field in the page editor: the page picker searches pages through the admin's
//! own `select-options/{field}` endpoint. The pages field answers the same way.

use serde_json::{Value, json};
use tbtop_admin::prelude::*;

use crate::site::Site;
use crate::store::PageRow;

/// How many pages one search returns.
const SEARCH_LIMIT: u64 = 20;

/// `field` (a renamed link field) wired to search pages; `page_url` is the editor's URL.
pub(crate) fn editor_field(
    field: FieldBuilder,
    site: &Site,
    page_url: &str,
    locales: &[String],
    default: &str,
) -> FieldBuilder {
    let endpoint = format!("{page_url}/select-options/{}", field.name());
    let field = field.set("searchEndpoint", endpoint).set("locales", json!(locales)).set("defaultLocale", default);
    with_page_options(field, site, default)
}

/// Answers the field's `select-options` requests with pages: a name search, and the
/// stored ids back to options.
pub(crate) fn with_page_options(field: FieldBuilder, site: &Site, default: &str) -> FieldBuilder {
    let (search, load) = (site.clone(), site.clone());
    let (search_default, load_default) = (default.to_string(), default.to_string());
    field
        .options_using(move |term, _| {
            let (site, default) = (search.clone(), search_default.clone());
            async move {
                let pages = site.store.search_pages(&term, SEARCH_LIMIT).await.map_err(AdminError::internal)?;
                Ok(pages.iter().map(|p| option(p, &default)).collect())
            }
        })
        .on_load(move |values, _| {
            let (site, default) = (load.clone(), load_default.clone());
            async move {
                let ids: Vec<i64> = values.iter().filter_map(id).collect();
                let pages = site.store.pages(&ids).await.map_err(AdminError::internal)?;
                Ok(pages.iter().map(|p| option(p, &default)).collect())
            }
        })
}

fn id(value: &Value) -> Option<i64> {
    value.as_i64().or_else(|| value.as_str()?.parse().ok())
}

/// `{value, label}` with the label in the default locale. The admin's `FieldOption` has no
/// `names` (per-locale names), so the label row shows no page-name placeholders yet.
fn option(page: &PageRow, default: &str) -> FieldOption {
    let names = page.translations("name");
    let label = names.get(default).and_then(Value::as_str).filter(|s| !s.is_empty()).map(str::to_string);
    FieldOption::new(page.id, label.unwrap_or_else(|| page.id.to_string()))
}
