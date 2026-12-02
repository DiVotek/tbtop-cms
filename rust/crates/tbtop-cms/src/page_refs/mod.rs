//! The `pages` field: an ordered pick of pages (related posts, a featured list). On the
//! wire it is a multiple, searchable select; its prop is `[{id, name, url}]`, the live
//! pages with a name and a URL in the locale, in the picked order. A port of PHP `Pages` +
//! `PageRefList`.
//!
//! ```ignore
//! fn form(&self, s: &S) -> Vec<FieldBuilder> {
//!     fields![s.text("heading"), pages("related").label("Related posts")]
//! }
//! ```

mod admin;

use futures::future::join_all;
use serde_json::{Value, json};
use tbtop_admin::dsl::{FieldBuilder, S};

use crate::blocks::ResolveContext;
use crate::forms::{FIELD_MARKER, FieldResolver};
use crate::store::PageRow;

pub(crate) use admin::editor_field;

/// The resolver key of a pages field (its wire kind is `select`).
pub const KIND: &str = "pages";

/// A pages field named `name`. Not translatable: one pick serves every locale.
pub fn pages(name: impl Into<String>) -> FieldBuilder {
    FieldBuilder::from(S::new().select(name).multiple().searchable()).set(FIELD_MARKER, KIND)
}

/// Resolves `pages` fields; the lookups batch with the request's other page reads.
pub struct PagesResolver;

impl FieldResolver for PagesResolver {
    async fn resolve(&self, value: Value, _field: &FieldBuilder, ctx: &ResolveContext) -> Value {
        let items = join_all(ids(&value).into_iter().map(|id| item(id, ctx))).await;
        Value::Array(items.into_iter().flatten().collect())
    }
}

async fn item(id: i64, ctx: &ResolveContext) -> Option<Value> {
    let (page, url) = futures::join!(ctx.page(id), ctx.page_url(id));
    let name = name(&page?, ctx)?;
    Some(json!({ "id": id.to_string(), "name": name, "url": url? }))
}

/// Positive ids (numbers or digit strings), first occurrence kept.
fn ids(value: &Value) -> Vec<i64> {
    let mut out = Vec::new();
    for item in value.as_array().into_iter().flatten() {
        let id = match item {
            Value::Number(n) => n.as_i64(),
            Value::String(s) if !s.is_empty() && s.len() <= 18 && s.bytes().all(|b| b.is_ascii_digit()) => {
                s.parse().ok()
            }
            _ => None,
        };
        if let Some(id) = id.filter(|id| *id > 0 && !out.contains(id)) {
            out.push(id);
        }
    }
    out
}

/// The name in the locale, else in the default locale, else any.
fn name(page: &PageRow, ctx: &ResolveContext) -> Option<String> {
    let names = page.translations("name");
    let text = |locale: &str| names.get(locale).and_then(Value::as_str).filter(|s| !s.trim().is_empty());
    text(ctx.locale())
        .or_else(|| text(&ctx.locales.fallback))
        .or_else(|| names.values().filter_map(Value::as_str).find(|s| !s.trim().is_empty()))
        .map(str::to_string)
}
