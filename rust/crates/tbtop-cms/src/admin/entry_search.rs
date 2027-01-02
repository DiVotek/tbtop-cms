//! The `collection` field's picker endpoint.

use laravel::http::{IntoResponse, Json, Request, Response};
use serde_json::{Map, Value, json};

use crate::site::Site;
use crate::store::EntryRow;

/// `POST {panel}/entry-search`, mounted by [`CmsAdmin::cms`](super::CmsAdmin::cms) behind the
/// panel's sign-in: the `collection` field's picker. `{collection, search}` →
/// the first 20 entries by the editor's order whose title holds `search`; `{collection,
/// ids}` → those entries in the order given. Drafts are offered and marked.
pub(super) async fn entry_search(site: Site, request: Request) -> laravel::Result<Response> {
    let body: Map<String, Value> = request.parse()?;
    let key = body.get("collection").and_then(Value::as_str).unwrap_or_default();
    if !site.registries.collections.has(key) {
        return Ok(Json(json!({ "options": [] })).into_response());
    }
    let option = |e: &EntryRow| {
        let label = if e.title.is_empty() { format!("#{}", e.id) } else { e.title.clone() };
        json!({ "value": e.id.to_string(), "label": label, "draft": !e.is_published() })
    };
    let options: Vec<Value> = if let Some(ids) = body.get("ids") {
        let ids = crate::collections::pick_ids(ids);
        let entries = site.store.entries(key, true).await.map_err(|e| laravel::Error::msg(e.to_string()))?;
        ids.iter().filter_map(|id| entries.iter().find(|e| e.id == *id)).map(option).collect()
    } else {
        let term = body.get("search").and_then(crate::forms::php_string).unwrap_or_default();
        let found =
            site.store.search_entries(key, term.trim(), 20).await.map_err(|e| laravel::Error::msg(e.to_string()))?;
        found.iter().map(option).collect()
    };
    Ok(Json(json!({ "options": options })).into_response())
}
