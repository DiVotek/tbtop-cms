//! Props from a form: each field resolved by its kind. A port of PHP `FormResolver`.
//!
//! Input is untrusted editor data already in the page's locale; every rule checks the
//! value's type and yields null (or an empty list) instead of passing junk through. A kind
//! with a registered [`FieldType`] (`link`, `richtext`, `pages`, a host's own) resolves
//! through it; a kind that is neither registered nor built in logs and yields null. The
//! fields of a form, and the rows of a repeater, resolve together, so their lookups batch.
//!
//! Not ported in the spike (each logs and resolves empty): `media` and `collection`.

mod erased;
mod field_type;
mod fields;
mod rules;

use futures::future::join_all;
use serde_json::{Map, Value};
use tbtop_admin::dsl::FieldBuilder;

use crate::BoxFuture;
use crate::blocks::{ResolveContext, resolve_list};

pub use erased::AnyFieldType;
pub use field_type::{FieldType, field};
pub use fields::{BLOCKS_KIND, FIELD_MARKER, blocks};
pub(crate) use fields::{FieldInfo, info, translatable_paths};
pub use rules::php_string;

/// Every field of `fields` resolved from `input` by its kind.
pub fn resolve<'a>(
    fields: &'a [FieldBuilder],
    input: &'a Map<String, Value>,
    ctx: &'a ResolveContext,
) -> BoxFuture<'a, Map<String, Value>> {
    Box::pin(async move {
        let resolved = join_all(fields.iter().map(|field| async move {
            let info = info(field);
            let value = input.get(&info.name).cloned().unwrap_or(Value::Null);
            let resolved = one(field, &info, value, ctx).await;
            (info.name, resolved)
        }))
        .await;
        resolved.into_iter().collect()
    })
}

async fn one(field: &FieldBuilder, info: &FieldInfo, value: Value, ctx: &ResolveContext) -> Value {
    match info.kind.as_str() {
        BLOCKS_KIND => block_list(&value, ctx).await,
        "repeater" => Value::Array(repeater_rows(&info.children, &value, ctx).await),
        _ => match ctx.registries().fields.get(&info.resolver) {
            Some(field_type) => field_type.resolve(value, field, ctx).await,
            None if info.marked || !rules::is_built_in(info) => unknown(info),
            None => rules::scalar(info, &value),
        },
    }
}

fn unknown(info: &FieldInfo) -> Value {
    tracing::warn!(kind = info.resolver, field = info.name, "cms.field_kind_unknown");
    Value::Null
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
    let rows = join_all(items.into_iter().filter_map(Value::as_object).map(|item| resolve(children, item, ctx))).await;
    rows.into_iter().filter(|row| !row.values().all(rules::is_empty)).map(Value::Object).collect()
}
