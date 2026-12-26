//! The block editor: one tab per stored block, its fields renamed `block_{id}_{field}`,
//! plus an "Add block" tab. A shared block's tab has no fields: it links to the shared
//! block and can detach it; an inline block can be made shared. A reference whose shared
//! block is gone gets a tab that can only remove it. A port of PHP
//! `PageEditBlockTabs` without the problem-blocks modal and starter blocks.

use crate::admin::{tr, ui_locale};
use std::collections::HashMap;

use serde_json::{Map, Value, json};
use tbtop_admin::prelude::*;

use futures::future::join_all;

use super::Editor;
use crate::admin::shared_blocks::kind_label;
use crate::admin::{EditorContext, SharedBlockEditPage};
use crate::registry::Registries;
use crate::store::{SharedBlockRow, shared_ref};

/// The stored envelope rows (`{id, kind, active, sort, data}`) in display order.
pub(in crate::admin) fn rows(content: Option<&Value>) -> Vec<Map<String, Value>> {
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
pub(in crate::admin) fn record(rows: &[Map<String, Value>], registries: &Registries) -> Map<String, Value> {
    let mut values = Map::new();
    for (index, row) in rows.iter().enumerate() {
        let Some(block) = registries.blocks.get(kind(row)) else { continue };
        let id = id(row);
        let data = row.get("data").and_then(Value::as_object);
        values.insert(key(&id, "active"), json!(row.get("active") != Some(&Value::Bool(false))));
        values.insert(key(&id, "sort"), row.get("sort").cloned().unwrap_or(json!(index)));
        if shared_ref(&Value::Object(row.clone())).is_some() {
            continue;
        }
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
            let shared = shared_ref(&Value::Object(row.clone())).is_some();
            let mut data = row.get("data").and_then(Value::as_object).cloned().unwrap_or_default();
            for field in block.form(&S::new()).into_iter().filter(|_| !shared) {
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
            if !shared {
                row.insert("data".into(), Value::Object(data));
            }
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

/// A new reference to `shared` after the last block.
pub(super) fn new_shared_row(shared: &SharedBlockRow, rows: &[Value]) -> Value {
    let mut row = new_row(&shared.kind, rows);
    let row_map = row.as_object_mut().expect("a new row is an object");
    row_map.remove("data");
    row_map.insert("shared".into(), json!(shared.id));
    row
}

/// One tab per editable row: its fields (renamed, then shown as their field type wants)
/// or, for a shared one, where it comes from; active and sort, and the row's actions.
pub(super) async fn tabs(
    s: &S,
    rows: &[Map<String, Value>],
    fields: &EditorContext,
    editor: &Editor,
    shared: &HashMap<i64, SharedBlockRow>,
) -> Result<Vec<TabPanel>, AdminError> {
    let ui = ui_locale(s);
    let mut tabs = Vec::new();
    for row in rows {
        let Some(block) = editor.site.registries.blocks.get(kind(row)) else { continue };
        let id = id(row);
        let reference = shared_ref(&Value::Object(row.clone()));
        let source = reference.and_then(|r| shared.get(&r)).filter(|b| b.kind == kind(row));
        if reference.is_some() && source.is_none() {
            tabs.push(missing_shared_tab(s, editor, &id));
            continue;
        }
        let body = match source {
            Some(source) => {
                let url = SharedBlockEditPage::url(&s.ctx, &[("shared", &source.id)])?;
                let info = crate::lang::t_with(ui, "shared-blocks.reference.info", &[("name", &source.name)]);
                let actions = [
                    s.action(format!("editShared_{id}"))
                        .label(tr(ui, "shared-blocks.reference.edit_source"))
                        .icon("pencil")
                        .url(url),
                    editor.detach_action(s, &id),
                ];
                s.stack((s.display_text(info).variant(TextVariant::Muted), s.actions_row(actions))).into_node()
            }
            None => {
                let renamed = block.form(s).into_iter().map(|field| {
                    let name = key(&id, field.name());
                    fields.field(field.renamed(name))
                });
                let inputs: Vec<FieldBuilder> = join_all(renamed).await;
                s.stack((s.stack(inputs), s.actions_row([editor.share_action(s, &id)]))).into_node()
            }
        };
        let label = match source {
            Some(source) => format!("{} · {}", kind_label(&editor.site, kind(row)), source.name),
            None => block.label().unwrap_or(kind(row)).to_string(),
        };
        let mut tab = s.tab(key(&id, "tab"), label).schema((
            body,
            s.row((
                s.boolean(key(&id, "active")).label(tr(ui, "pages.blocks.active")),
                s.number(key(&id, "sort")).label(tr(ui, "pages.rust.sort")),
            )),
            editor.remove_action(s, &id),
        ));
        if row.get("active") == Some(&Value::Bool(false)) {
            tab = tab.badge("·");
        }
        tabs.push(tab);
    }
    Ok(tabs)
}

/// The tab of a reference whose shared block was deleted (or changed kind): nothing to
/// edit, only a way to drop the row, so the page never hides a block it still stores.
fn missing_shared_tab(s: &S, editor: &Editor, id: &str) -> TabPanel {
    let ui = ui_locale(s);
    let info = tr(ui, "pages.rust.the_shared_block_this_place");
    s.tab(key(id, "tab"), tr(ui, "pages.rust.shared_block_is_missing"))
        .schema((s.display_text(info).variant(TextVariant::Muted), editor.remove_action(s, id)))
        .badge("!")
}
