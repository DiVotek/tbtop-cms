//! A stored block list → resolved blocks. A port of PHP `BlockContentResolver`.
//!
//! Rows are ordered by `sort` (array index when missing, stable); inactive rows and rows of
//! an unregistered kind are skipped; a block whose resolve() fails is logged and left out,
//! so the page still renders. Shared blocks (`"shared": id`) are not ported in the spike
//! and are skipped like a missing shared block.

use futures::future::join_all;
use serde::{Deserialize, Serialize};
use serde_json::Value;
use tbtop_admin::dsl::S;

use super::{Input, ResolveContext};
use crate::forms::translatable_paths;

/// One block ready for the site: `{id, kind, props}`.
#[derive(Clone, Debug, PartialEq, Serialize, Deserialize)]
pub struct ResolvedBlock {
    pub id: String,
    pub kind: String,
    pub props: Value,
}

/// The blocks of `content` in order. They resolve together, so their lookups batch.
pub async fn resolve_list(content: &[Value], ctx: &ResolveContext) -> Vec<ResolvedBlock> {
    join_all(sorted(content).into_iter().map(|raw| resolve_one(raw, ctx))).await.into_iter().flatten().collect()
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

async fn resolve_one(raw: &Value, ctx: &ResolveContext) -> Option<ResolvedBlock> {
    let kind = raw.get("kind")?.as_str()?;
    let id = raw.get("id")?.as_str()?;
    if raw.get("active") == Some(&Value::Bool(false)) || raw.get("shared").is_some_and(|s| !s.is_null()) {
        return None;
    }
    let block = ctx.registries().blocks.get(kind)?;
    let data = raw.get("data").and_then(Value::as_object).cloned().unwrap_or_default();
    let paths = translatable_paths(&block.form(&S::new()));
    let input = Input::new(ctx.locales.flatten(&data, Some(&paths)));
    match block.resolve(input, ctx).await {
        Ok(props) => Some(ResolvedBlock { id: id.to_string(), kind: kind.to_string(), props }),
        Err(e) => {
            tracing::warn!(kind, id, error = %e, "block.resolve_failed");
            None
        }
    }
}
