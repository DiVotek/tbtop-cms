//! The block editor: one tab per stored block, its fields renamed `block_{id}_{field}`,
//! plus an "Add block" tab. A port of PHP `PageEditBlockTabs` without shared blocks,
//! the problem-blocks modal and starter blocks.

use serde_json::{Map, Value, json};
use tbtop_admin::prelude::*;

use futures::future::join_all;

use crate::admin::EditorContext;
use crate::registry::Registries;

/// The stored envelope rows (`{id, kind, active, sort, data}`) in display order.
pub(super) fn rows(content: Option<&Value>) -> Vec<Map<String, Value>> {
    let mut rows: Vec<Map<String, Value>> =
        content.and_then(Value::as_array).into_iter().flatten().filter_map(|r| r.as_object().cloned()).collect();
    rows.sort_by_key(|r| r.get("sort").and_then(Value::as_i64).unwrap_or(i64::MAX));
    rows
}

fn id(row: &Map<String, Value>) -> String {
    row.get("id").and_then(Value::as_str).unwrap_or_default().to_string()
}

fn kind(row: &Map<String, Value>) -> &str {
    row.get("kind").and_then(Value::as_str).unwrap_or_default()
}

fn key(id: &str, field: &str) -> String {
    format!("block_{id}_{field}")
}

/// `block_{id}_*` record values of every editable row.
pub(super) fn record(rows: &[Map<String, Value>], registries: &Registries) -> Map<String, Value> {
    let mut values = Map::new();
    for (index, row) in rows.iter().enumerate() {
        let Some(block) = registries.blocks.get(kind(row)) else { continue };
        let id = id(row);
        let data = row.get("data").and_then(Value::as_object);
        values.insert(key(&id, "active"), json!(row.get("active") != Some(&Value::Bool(false))));
        values.insert(key(&id, "sort"), row.get("sort").cloned().unwrap_or(json!(index)));
        for field in block.form(&S::new()) {
            if let Some(value) = data.and_then(|d| d.get(field.name())) {
                values.insert(key(&id, field.name()), value.clone());
            }
        }
    }
    values
}

/// The rows with the submitted values written in. A row of an unregistered kind keeps
/// its stored values: dropping a block type must not make its pages unsavable.
pub(super) fn apply(rows: &[Map<String, Value>], form: &Map<String, Value>, registries: &Registries) -> Vec<Value> {
    rows.iter()
        .map(|row| {
            let mut row = row.clone();
            let Some(block) = registries.blocks.get(kind(&row)) else { return Value::Object(row) };
            let id = id(&row);
            let mut data = row.get("data").and_then(Value::as_object).cloned().unwrap_or_default();
            for field in block.form(&S::new()) {
                if let Some(value) = form.get(&key(&id, field.name())) {
                    data.insert(field.name().to_string(), value.clone());
                }
            }
            if let Some(active) = form.get(&key(&id, "active")) {
                row.insert("active".into(), json!(active.as_bool().unwrap_or(true)));
            }
            if let Some(sort) = form.get(&key(&id, "sort")).and_then(Value::as_i64) {
                row.insert("sort".into(), json!(sort));
            }
            row.insert("data".into(), Value::Object(data));
            Value::Object(row)
        })
        .collect()
}

/// A new, empty block of `kind` after the last one.
pub(super) fn new_row(kind: &str, rows: &[Value]) -> Value {
    let last = rows.iter().filter_map(|r| r.get("sort").and_then(Value::as_i64)).max().unwrap_or(-1);
    let id = laravel::str::ulid().to_string().to_lowercase();
    json!({ "id": id, "kind": kind, "active": true, "sort": last + 1, "data": {} })
}

/// One tab per editable row: its fields (renamed, then shown as their field type wants),
/// active and sort, and a remove button.
pub(super) async fn tabs(
    s: &S,
    rows: &[Map<String, Value>],
    editor: &EditorContext,
    remove: impl Fn(&str) -> ActionBuilder,
) -> Vec<TabPanel> {
    let mut tabs = Vec::new();
    for row in rows {
        let Some(block) = editor.site.registries.blocks.get(kind(row)) else { continue };
        let id = id(row);
        let renamed = block.form(s).into_iter().map(|field| {
            let name = key(&id, field.name());
            editor.field(field.renamed(name))
        });
        let fields: Vec<FieldBuilder> = join_all(renamed).await;
        let mut tab = s.tab(key(&id, "tab"), block.label().unwrap_or(kind(row))).schema((
            s.stack(fields),
            s.row((s.boolean(key(&id, "active")).label("Active"), s.number(key(&id, "sort")).label("Sort"))),
            remove(&id),
        ));
        if row.get("active") == Some(&Value::Bool(false)) {
            tab = tab.badge("·");
        }
        tabs.push(tab);
    }
    tabs
}
