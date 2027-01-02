//! A layout's stored rows → `{key, data}` for the site.

use serde_json::{Map, Value, json};
use tbtop_admin::dsl::S;

use super::AnyLayout;
use crate::blocks::{ResolveContext, ResolvedBlock};
use crate::forms::{self, BLOCKS_KIND};
use crate::site::spec;
use crate::store::LayoutRow;

/// `{key, data}` as the site gets it, each block list field as a render spec.
pub async fn for_site(
    key: &str,
    layout: &dyn AnyLayout,
    rows: &[LayoutRow],
    ctx: &ResolveContext,
    root_kind: &str,
) -> Value {
    let fields = layout.fields(&S::new());
    let block_fields: Vec<String> =
        fields.iter().map(forms::info).filter(|f| f.kind == BLOCKS_KIND).map(|f| f.name).collect();

    let mut input = ctx.locales.flatten(&stored_values(key, &fields, rows), Some(&forms::translatable_paths(&fields)));
    for field in &block_fields {
        let content = rows.iter().find(|r| r.slot == format!("{key}.{field}")).and_then(|r| r.content.clone());
        input.insert(field.clone(), content.unwrap_or(Value::Array(vec![])));
    }

    let mut data = layout.resolve(&input, ctx).await.unwrap_or_else(|e| {
        tracing::warn!(layout = key, error = %e, "layout.resolve_failed");
        Map::new()
    });
    for field in &block_fields {
        let blocks: Vec<ResolvedBlock> =
            data.get(field).cloned().and_then(|v| serde_json::from_value(v).ok()).unwrap_or_default();
        data.insert(field.clone(), spec::assemble(&blocks, root_kind));
    }
    json!({ "key": key, "data": data })
}

/// The layout's own row values (block lists left out), defaults for unset fields.
fn stored_values(key: &str, fields: &[tbtop_admin::dsl::FieldBuilder], rows: &[LayoutRow]) -> Map<String, Value> {
    let stored = rows.iter().find(|r| r.slot == key).and_then(|r| r.data.as_ref()).and_then(Value::as_object);
    let mut values = Map::new();
    for info in fields.iter().map(forms::info).filter(|f| f.kind != BLOCKS_KIND) {
        let value = stored.and_then(|s| s.get(&info.name)).cloned().or(info.default).unwrap_or(Value::Null);
        values.insert(info.name, value);
    }
    values
}
