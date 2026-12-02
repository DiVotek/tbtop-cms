//! A stored block list → resolved blocks. A port of PHP `BlockContentResolver`.
//!
//! Rows are ordered by `sort` (array index when missing, stable), inactive rows and rows of
//! an unregistered kind are skipped, and a block whose resolve() fails is logged and left
//! out: the page still renders. Shared blocks (`"shared": id`) are not ported in the spike
//! and are skipped like a missing shared block.

use serde_json::{Map, Value};
use tbtop_admin::dsl::S;

use crate::block::{ResolveContext, ResolvedBlock};
use crate::fields::translatable_paths;

pub fn resolve(content: &[Value], ctx: &ResolveContext) -> Vec<ResolvedBlock> {
    sorted(content).into_iter().filter_map(|raw| resolve_one(raw, ctx)).collect()
}

fn sorted(content: &[Value]) -> Vec<&Value> {
    let mut rows: Vec<(i64, &Value)> = content
        .iter()
        .enumerate()
        .map(|(i, raw)| (raw.get("sort").and_then(Value::as_i64).unwrap_or(i as i64), raw))
        .collect();
    rows.sort_by_key(|(sort, _)| *sort);
    rows.into_iter().map(|(_, raw)| raw).collect()
}

fn resolve_one(raw: &Value, ctx: &ResolveContext) -> Option<ResolvedBlock> {
    let kind = raw.get("kind")?.as_str()?;
    let id = raw.get("id")?.as_str()?;
    if raw.get("active") == Some(&Value::Bool(false)) || raw.get("shared").is_some_and(|s| !s.is_null()) {
        return None;
    }
    let block = ctx.registries.blocks.get(kind)?;
    let data = raw.get("data").and_then(Value::as_object).cloned().unwrap_or_default();
    let paths = translatable_paths(&block.form(&S::new()));
    let flat: Map<String, Value> = ctx.locales.flatten(&data, Some(&paths));
    match block.resolve(&flat, ctx) {
        Ok(props) => Some(ResolvedBlock { id: id.to_string(), kind: kind.to_string(), props }),
        Err(e) => {
            tracing::warn!(kind, id, error = %e, "block.resolve_failed");
            None
        }
    }
}
