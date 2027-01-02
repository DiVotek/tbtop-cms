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
use serde::{Deserialize, Deserializer, Serialize};
use serde_json::Value;
use tbtop_admin::dsl::{FieldBuilder, S};

use crate::admin::EditorContext;
use crate::blocks::{ResolveContext, ResolveError};
use crate::forms::{FieldType, field};
use crate::store::PageRow;

/// A pages field named `name`. Not translatable: one pick serves every locale.
pub fn pages(name: impl Into<String>) -> FieldBuilder {
    field::<Pages>(&S::new(), &name.into())
}

/// The `pages` field type: a `select` on the wire, marked `cmsField: pages`. The lookups
/// batch with the request's other page reads.
#[derive(Default)]
pub struct Pages;

impl FieldType for Pages {
    const KIND: &'static str = "pages";
    type Stored = PageIds;
    type Prop = Vec<PageRef>;

    fn field(s: &S, name: &str) -> FieldBuilder {
        s.select(name).multiple().searchable().into()
    }

    async fn resolve(
        &self,
        value: Option<PageIds>,
        _field: &FieldBuilder,
        ctx: &ResolveContext,
    ) -> Result<Vec<PageRef>, ResolveError> {
        let ids = value.map(|v| v.0).unwrap_or_default();
        let items = join_all(ids.into_iter().map(|id| item(id, ctx))).await;
        Ok(items.into_iter().flatten().collect())
    }

    async fn editor(&self, field: FieldBuilder, ctx: &EditorContext) -> FieldBuilder {
        admin::editor_field(field, ctx)
    }
}

/// One picked page as the site gets it.
#[derive(Clone, Debug, PartialEq, Serialize)]
pub struct PageRef {
    pub id: String,
    pub name: String,
    pub url: String,
}

/// The stored pick: positive ids (numbers or digit strings), first occurrence kept. Any
/// other item, or a value that is not a list, is skipped rather than rejected.
#[derive(Clone, Debug, Default, PartialEq, Eq)]
pub struct PageIds(pub Vec<i64>);

impl<'de> Deserialize<'de> for PageIds {
    fn deserialize<D: Deserializer<'de>>(deserializer: D) -> Result<Self, D::Error> {
        Ok(Self(ids(&Value::deserialize(deserializer)?)))
    }
}

async fn item(id: i64, ctx: &ResolveContext) -> Option<PageRef> {
    let (page, url) = futures::join!(ctx.page(id), ctx.page_url(id));
    let name = name(&page?, ctx)?;
    Some(PageRef { id: id.to_string(), name, url: url? })
}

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
