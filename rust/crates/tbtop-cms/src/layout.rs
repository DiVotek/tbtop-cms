//! Layouts: what wraps a page, filled once for every page that uses it. The Shell wraps
//! every page. A port of PHP `Layout`, `LayoutResolver` (without its cache yet).

use serde_json::{Map, Value, json};
use tbtop_admin::dsl::{FieldBuilder, S};

use crate::block::{BlockError, ResolveContext};
use crate::fields::{self, BLOCKS_KIND};
use crate::form_resolver;
use crate::spec;
use crate::store::LayoutRow;

/// A layout. Register with `#[tbtop_cms::layout]` (key from the struct name) or
/// `#[tbtop_cms::layout(shell)]` for the Shell.
pub trait Layout: Send + Sync + 'static {
    fn label(&self) -> &str;

    /// Top-level fields; `tbtop_cms::fields::blocks("banner")` adds a block list.
    fn fields(&self, s: &S) -> Vec<FieldBuilder>;

    /// The site's `data` from the stored values (already flattened to the locale, block
    /// lists already resolved). Default: every field by its kind.
    fn resolve(&self, input: &Map<String, Value>, ctx: &ResolveContext) -> Result<Map<String, Value>, BlockError> {
        Ok(form_resolver::resolve(&self.fields(&S::new()), input, ctx))
    }
}

/// `{key, data}` as the site gets it: each blocks field as a render spec.
pub fn for_site(key: &str, layout: &dyn Layout, rows: &[LayoutRow], ctx: &ResolveContext, root_kind: &str) -> Value {
    let (data, block_fields) = resolve_data(key, layout, rows, ctx);
    let mut data = data;
    for field in &block_fields {
        let blocks = data.get(field).cloned().unwrap_or(Value::Array(vec![]));
        let blocks: Vec<crate::ResolvedBlock> = serde_json::from_value(blocks).unwrap_or_default();
        data.insert(field.clone(), spec::assemble(&blocks, root_kind));
    }
    json!({ "key": key, "data": data })
}

/// The pre-layouts `cms.layout`: each blocks field's list. PHP sends `[]` when there is none.
pub fn legacy_blocks(key: &str, layout: &dyn Layout, rows: &[LayoutRow], ctx: &ResolveContext) -> Value {
    let (data, block_fields) = resolve_data(key, layout, rows, ctx);
    if block_fields.is_empty() {
        return Value::Array(vec![]);
    }
    let mut out = Map::new();
    for field in block_fields {
        out.insert(field.clone(), data.get(&field).cloned().unwrap_or(Value::Array(vec![])));
    }
    Value::Object(out)
}

fn resolve_data(
    key: &str,
    layout: &dyn Layout,
    rows: &[LayoutRow],
    ctx: &ResolveContext,
) -> (Map<String, Value>, Vec<String>) {
    let fields = layout.fields(&S::new());
    let stored = rows
        .iter()
        .find(|r| r.slot == key)
        .and_then(|r| r.data.as_ref())
        .and_then(Value::as_object)
        .cloned()
        .unwrap_or_default();

    let mut values = Map::new();
    let mut block_fields = Vec::new();
    for field in &fields {
        let info = fields::info(field);
        if info.kind == BLOCKS_KIND {
            block_fields.push(info.name);
            continue;
        }
        let value = stored.get(&info.name).cloned().or(info.default).unwrap_or(Value::Null);
        values.insert(info.name, value);
    }

    let paths = fields::translatable_paths(&fields);
    let mut input = ctx.locales.flatten(&values, Some(&paths));
    for field in &block_fields {
        let area = format!("{key}.{field}");
        let content = rows.iter().find(|r| r.slot == area).and_then(|r| r.content.clone());
        input.insert(field.clone(), content.unwrap_or(Value::Array(vec![])));
    }

    let data = layout.resolve(&input, ctx).unwrap_or_else(|e| {
        tracing::warn!(layout = key, error = %e, "layout.resolve_failed");
        Map::new()
    });
    (data, block_fields)
}
