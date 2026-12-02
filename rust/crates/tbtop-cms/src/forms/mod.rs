//! Props from a form: each field resolved by its kind. A port of PHP `FormResolver`.
//!
//! Input is untrusted editor data already in the page's locale; every rule checks the
//! value's type and yields null (or an empty list) instead of passing junk through.
//!
//! Not ported in the spike (each logs and yields null): `media`, `link`, `pages`,
//! `collection` and `richtext`, which need media URLs, page lookups and Lexical → HTML.

mod fields;
mod rules;

use serde_json::{Map, Value};
use tbtop_admin::dsl::FieldBuilder;

use crate::BoxFuture;
use crate::blocks::{ResolveContext, resolve_list};

pub use fields::{BLOCKS_KIND, blocks};
pub(crate) use fields::{FieldInfo, info, translatable_paths};
pub use rules::php_string;

/// Every field of `fields` resolved from `input` by its kind.
pub fn resolve<'a>(
    fields: &'a [FieldBuilder],
    input: &'a Map<String, Value>,
    ctx: &'a ResolveContext,
) -> BoxFuture<'a, Map<String, Value>> {
    Box::pin(async move {
        let mut out = Map::new();
        for field in fields {
            let info = info(field);
            let value = input.get(&info.name).unwrap_or(&Value::Null);
            let resolved = match info.kind.as_str() {
                BLOCKS_KIND => block_list(value, ctx).await,
                "repeater" => Value::Array(repeater_rows(&info.children, value, ctx).await),
                _ => rules::scalar(&info, value),
            };
            out.insert(info.name, resolved);
        }
        out
    })
}

async fn block_list(value: &Value, ctx: &ResolveContext) -> Value {
    let list = value.as_array().cloned().unwrap_or_default();
    serde_json::to_value(resolve_list(&list, ctx).await).unwrap_or(Value::Array(vec![]))
}

/// A repeater's rows, each resolved by the item fields; blank rows are dropped.
async fn repeater_rows(children: &[FieldBuilder], value: &Value, ctx: &ResolveContext) -> Vec<Value> {
    let items: Vec<&Value> = match value {
        Value::Array(a) => a.iter().collect(),
        Value::Object(o) => o.values().collect(),
        _ => vec![],
    };
    let mut rows = Vec::new();
    for item in items.into_iter().filter_map(Value::as_object) {
        let row = resolve(children, item, ctx).await;
        if !row.values().all(rules::is_empty) {
            rows.push(Value::Object(row));
        }
    }
    rows
}
