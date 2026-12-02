//! `/admin/cms/collections`: a tab per collection (the built-ins first), each with its
//! entries table and an "Add" modal; `/admin/cms/collections/{collection}/{entry}/edit`: the
//! entry editor. A port of PHP `CollectionEntriesPage`, `CollectionTable` and
//! `CollectionEntryEditPage` (no audit, no related-entries table on a page editor).

use std::sync::Arc;

use laravel::db::col;
use serde::Deserialize;
use serde_json::{Map, Value, json};
use tbtop_admin::prelude::*;

use crate::collections::{AnyCollection, EntryForm};
use crate::site::Site;
use crate::store::EntryRow;

/// The tabs node's name: the open tab is `?tab[collections]=key`.
const TABS: &str = "collections";

pub struct CollectionsPage {
    pub(in crate::admin) site: Site,
}

pub struct CollectionEntryPage {
    pub(in crate::admin) site: Site,
}

#[derive(Deserialize)]
struct RowKey {
    id: i64,
}

/// A collection's table name: `entries_{key}`, `-` as `_`.
fn table_name(key: &str) -> String {
    format!("entries_{}", key.replace('-', "_"))
}

fn now() -> i64 {
    laravel::now().timestamp().as_second()
}

fn internal(e: impl std::error::Error + Send + Sync + 'static) -> AdminError {
    AdminError::internal(e)
}

#[async_trait]
impl Page for CollectionsPage {
    fn path(&self) -> &str {
        "cms/collections"
    }

    fn title(&self) -> &str {
        "Collections"
    }

    fn nav_group(&self) -> Option<&str> {
        Some("Content")
    }

    fn icon(&self) -> Option<&str> {
        Some("library")
    }

    fn nav_sort(&self) -> i32 {
        15
    }

    async fn structure(&self, s: &S) -> Result<Node, AdminError> {
        let edit = CollectionEntryPage::url(&s.ctx, &[("collection", &"__key__"), ("entry", &"__id__")])?;
        let registry = &self.site.registries.collections;
        let tabs = registry.keys().into_iter().filter_map(|key| {
            let collection = registry.get(&key)?;
            let edit = edit.replace("__key__", &key);
            Some(s.tab(key.clone(), collection.label()).schema((
                s.flex().justify(Justify::End).schema((s.spacer(), self.create_action(s, &key, &collection, &edit))),
                self.table(s, &key, edit),
            )))
        });
        Ok(s.stack((s.tabs().persist_in_url(TABS).tabs(tabs.collect::<Vec<_>>()),)))
    }
}

impl CollectionsPage {
    fn table(&self, s: &S, key: &str, edit: String) -> TableBuilder {
        let name = table_name(key);
        s.table(name.clone())
            .source(crate::admin::driver::source("tbtop_entries"))
            .driver(crate::admin::driver::sql())
            .scope(col("collection").eq(key.to_string()))
            .columns([
                Column::new("title").label("Name").emphasized().uses(["id"]).format_using(|value, row| {
                    match value.as_str() {
                        Some(title) if !title.is_empty() => value.clone(),
                        _ => Value::from(format!("#{}", row.get("id").map(Value::to_string).unwrap_or_default())),
                    }
                }),
                Column::new("status").label("Status").badge([
                    (EntryRow::PUBLISHED, BadgeSpec::new("Published", Color::Success)),
                    (EntryRow::DRAFT, BadgeSpec::new("Draft", Color::Gray)),
                ]),
                Column::new("updated_at").label("Updated").datetime("Y-m-d H:i").muted(),
            ])
            .searchable(["title"])
            .reorderable("sort_order")
            .empty_state("No entries yet", Some("Add the first one."), Some("library"))
            .record_url(move |row| {
                let id = row.get("id").map(Value::to_string).unwrap_or_default();
                Value::from(edit.replace("__id__", &id))
            })
            .row_actions([self.delete_action(s, key, &name)])
    }

    fn create_action(&self, s: &S, key: &str, collection: &Arc<dyn AnyCollection>, edit: &str) -> ActionBuilder {
        let suffix = format!("_{}", key.replace('-', "_"));
        let title = format!("New {}", collection.singular_label());
        let (site, key_owned, target, edit) =
            (self.site.clone(), key.to_string(), collection.clone(), edit.to_string());
        let create = s.action(format!("entryCreateSave{suffix}")).label("Create").color(Color::Primary).on_form(
            move |ctx: ActionCtx| {
                let (site, key, target, edit) = (site.clone(), key_owned.clone(), target.clone(), edit.clone());
                async move {
                    let form = EntryForm { site: &site, key: &key, collection: target };
                    let id = form.create(&ctx.form, now()).await.map_err(internal)?;
                    Ok(Effects::new().close_modal().notify("Saved.").redirect(edit.replace("__id__", &id.to_string())))
                }
            },
        );
        let cancel = s
            .action(format!("entryCreateCancel{suffix}"))
            .label("Cancel")
            .on_click(|_| async { Ok(Effects::new().close_modal()) });
        let footer = s.flex().justify(Justify::End).gap(2).schema((s.spacer(), cancel, create));
        let body = s
            .form(format!("entryCreate{suffix}"), (entry_fields(s, collection.as_ref()), footer))
            .record(Map::from_iter([("status".to_string(), json!(EntryRow::PUBLISHED))]));
        s.action(format!("entryCreate{suffix}")).label(title.clone()).icon("plus").color(Color::Primary).modal(
            title,
            Some(body.into_node()),
            None,
        )
    }

    fn delete_action(&self, s: &S, key: &str, table: &str) -> ActionBuilder {
        let (site, key, table) = (self.site.clone(), key.to_string(), table.to_string());
        s.action(format!("{table}Delete"))
            .label("Delete")
            .icon("trash")
            .color(Color::Danger)
            .confirm("Delete this entry?", Some("It disappears from every block that lists it."))
            .on_row(move |ctx: RowCtx<RowKey>| {
                let (site, key, table) = (site.clone(), key.clone(), table.clone());
                async move {
                    let id = ctx.row.map(|r| r.id).ok_or_else(|| AdminError::not_found("No entry."))?;
                    // Only an entry of this table's collection.
                    if let Some(entry) = site.store.entry(id).await.map_err(internal)?.filter(|e| e.collection == key) {
                        site.store.delete_entry(entry.id).await.map_err(internal)?;
                    }
                    Ok(Effects::new().notify("Deleted.").refresh_table(table))
                }
            })
    }
}

/// The collection's fields under their own names, then the status switch.
fn entry_fields(s: &S, collection: &dyn AnyCollection) -> Node {
    let status = s
        .select("status")
        .label("Status")
        .required()
        .options([FieldOption::new(EntryRow::PUBLISHED, "Published"), FieldOption::new(EntryRow::DRAFT, "Draft")]);
    s.stack((s.stack(collection.fields(s)), status))
}

#[async_trait]
impl Page for CollectionEntryPage {
    fn path(&self) -> &str {
        "cms/collections/{collection}/{entry}/edit"
    }

    fn title(&self) -> &str {
        "Edit entry"
    }

    async fn structure(&self, s: &S) -> Result<Node, AdminError> {
        let key = s.ctx.param("collection").unwrap_or_default().to_string();
        let collection =
            self.site.registries.collections.get(&key).ok_or_else(|| AdminError::not_found("No collection."))?;
        let id: i64 =
            s.ctx.param("entry").and_then(|p| p.parse().ok()).ok_or_else(|| AdminError::not_found("No entry."))?;
        let entry = self.site.store.entry(id).await.map_err(internal)?.filter(|e| e.collection == key);
        let entry = entry.ok_or_else(|| AdminError::not_found("No entry."))?;
        let reload = Self::url(&s.ctx, &[("collection", &key), ("entry", &id)])?;
        let list = format!("{}?tab[{TABS}]={key}", CollectionsPage::url(&s.ctx, &[])?);

        let fields = crate::admin::EditorContext::new(&self.site, reload.clone()).await?;
        let mut edited = Vec::new();
        for field in collection.fields(s) {
            edited.push(fields.field(field).await);
        }
        let status = s
            .select("status")
            .label("Status")
            .required()
            .options([FieldOption::new(EntryRow::PUBLISHED, "Published"), FieldOption::new(EntryRow::DRAFT, "Draft")]);
        let save = s.action("save").label("Save").color(Color::Primary).submit();
        let back = s.action("back").label("Back").url(list);
        let heading = match entry.title.as_str() {
            "" => format!("{} · #{id}", collection.label()),
            title => format!("{} · {title}", collection.label()),
        };
        let site = self.site.clone();
        let form = s
            .form(
                "entryEditor",
                (
                    s.number("lock_version").into_node().meta_entry("hidden", true),
                    s.stack(edited),
                    status,
                    s.actions_row([back, save]),
                ),
            )
            .record(EntryForm::record(&entry))
            .on_submit(move |ctx: FormSubmitCtx| {
                let (site, key, target, entry, reload) =
                    (site.clone(), key.clone(), collection.clone(), entry.clone(), reload.clone());
                async move {
                    let form = EntryForm { site: &site, key: &key, collection: target };
                    if !form.update(&entry, &ctx.data, now()).await.map_err(internal)? {
                        return Ok(Effects::new().notify_level(
                            "Someone else saved this entry. Reload to see their changes.",
                            NotifyLevel::Error,
                        ));
                    }
                    Ok(Effects::new().notify("Saved.").redirect(reload))
                }
            });
        Ok(s.stack((s.heading(heading), form)))
    }
}

/// `POST {admin}/entry-search`: the `collection` field's picker. `{collection, search}` →
/// the first 20 entries by the editor's order whose title holds `search`; `{collection,
/// ids}` → those entries in the order given. Drafts are offered and marked.
pub async fn entry_search(
    site: laravel::container::Inject<Site>,
    request: laravel::http::Request,
) -> laravel::Result<laravel::http::Response> {
    use laravel::http::{IntoResponse, Json};

    let body: Map<String, Value> = request.parse()?;
    let key = body.get("collection").and_then(Value::as_str).unwrap_or_default();
    if !site.registries.collections.has(key) {
        return Ok(Json(json!({ "options": [] })).into_response());
    }
    let option = |e: &EntryRow| {
        let label = if e.title.is_empty() { format!("#{}", e.id) } else { e.title.clone() };
        json!({ "value": e.id.to_string(), "label": label, "draft": !e.is_published() })
    };
    let options: Vec<Value> = if let Some(ids) = body.get("ids") {
        let ids = crate::collections::pick_ids(ids);
        let entries = site.store.entries(key, true).await.map_err(|e| laravel::Error::msg(e.to_string()))?;
        ids.iter().filter_map(|id| entries.iter().find(|e| e.id == *id)).map(option).collect()
    } else {
        let term = body.get("search").and_then(crate::forms::php_string).unwrap_or_default();
        let found =
            site.store.search_entries(key, term.trim(), 20).await.map_err(|e| laravel::Error::msg(e.to_string()))?;
        found.iter().map(option).collect()
    };
    Ok(Json(json!({ "options": options })).into_response())
}
