//! `/admin/cms/collections`: a tab per collection (the built-ins first), each with its
//! entries table and an "Add" modal; `/admin/cms/collections/{collection}/{entry}/edit`: the
//! entry editor. The "New" modal and the editor build the entry's fields with one function. A port of PHP `CollectionEntriesPage`, `CollectionTable` and
//! `CollectionEntryEditPage` (no audit, no related-entries table on a page editor).

use crate::admin::{tr, tr_with, ui_locale};
use std::sync::Arc;

use laravel::db::col;
use serde::Deserialize;
use serde_json::{Map, Value, json};
use tbtop_admin::prelude::*;

use crate::admin::EditorContext;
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
        let editor = EditorContext::new(&self.site, Self::url(&s.ctx, &[])?).await?;
        let registry = &self.site.registries.collections;
        let mut tabs = Vec::new();
        for key in registry.keys() {
            let Some(collection) = registry.get(&key) else { continue };
            let edit = edit.replace("__key__", &key);
            let fields = entry_fields(s, collection.as_ref(), &editor).await;
            tabs.push(
                s.tab(key.clone(), collection.label()).schema((
                    s.flex()
                        .justify(Justify::End)
                        .schema((s.spacer(), self.create_action(s, &key, &collection, fields, &edit))),
                    self.table(s, &key, edit),
                )),
            );
        }
        Ok(s.stack((s.tabs().persist_in_url(TABS).tabs(tabs),)))
    }
}

impl CollectionsPage {
    fn table(&self, s: &S, key: &str, edit: String) -> TableBuilder {
        let ui = ui_locale(s);
        let name = table_name(key);
        s.table(name.clone())
            .source(crate::admin::driver::source("tbtop_entries"))
            .driver(crate::admin::driver::sql())
            .scope(col("collection").eq(key.to_string()))
            .columns([
                Column::new("title").label(tr(ui, "collections.columns.title")).emphasized().uses(["id"]).format_using(
                    |value, row| match value.as_str() {
                        Some(title) if !title.is_empty() => value.clone(),
                        _ => Value::from(format!("#{}", row.get("id").map(Value::to_string).unwrap_or_default())),
                    },
                ),
                Column::new("status").label(tr(ui, "collections.columns.status")).badge([
                    (EntryRow::PUBLISHED, BadgeSpec::new(tr(ui, "collections.status.published"), Color::Success)),
                    (EntryRow::DRAFT, BadgeSpec::new(tr(ui, "collections.status.draft"), Color::Gray)),
                ]),
                Column::new("updated_at").label(tr(ui, "collections.columns.updated_at")).datetime("Y-m-d H:i").muted(),
            ])
            .searchable(["title"])
            .reorderable("sort_order")
            .empty_state(
                tr(ui, "collections.empty.title"),
                Some(&*tr(ui, "collections.rust.add_the_first_one")),
                Some("library"),
            )
            .record_url(move |row| {
                let id = row.get("id").map(Value::to_string).unwrap_or_default();
                Value::from(edit.replace("__id__", &id))
            })
            .row_actions([self.delete_action(s, key, &name)])
    }

    fn create_action(
        &self,
        s: &S,
        key: &str,
        collection: &Arc<dyn AnyCollection>,
        fields: Node,
        edit: &str,
    ) -> ActionBuilder {
        let ui = ui_locale(s);
        let suffix = format!("_{}", key.replace('-', "_"));
        let title = tr_with(ui, "collections.rust.new_entry", &[("label", collection.singular_label())]);
        let (site, key_owned, target, edit) =
            (self.site.clone(), key.to_string(), collection.clone(), edit.to_string());
        let create = s
            .action(format!("entryCreateSave{suffix}"))
            .label(tr(ui, "collections.actions.create"))
            .color(Color::Primary)
            .on_form(move |ctx: ActionCtx| {
                let (site, key, target, edit) = (site.clone(), key_owned.clone(), target.clone(), edit.clone());
                async move {
                    let form = EntryForm { site: &site, key: &key, collection: target };
                    let id = form.create(&ctx.form, now()).await.map_err(internal)?;
                    Ok(Effects::new()
                        .close_modal()
                        .notify(tr(ui, "common.rust.saved"))
                        .redirect(edit.replace("__id__", &id.to_string())))
                }
            });
        let cancel = s
            .action(format!("entryCreateCancel{suffix}"))
            .label(tr(ui, "common.actions.cancel"))
            .on_click(|_| async { Ok(Effects::new().close_modal()) });
        let footer = s.flex().justify(Justify::End).gap(2).schema((s.spacer(), cancel, create));
        let body = s
            .form(format!("entryCreate{suffix}"), (fields, footer))
            .record(Map::from_iter([("status".to_string(), json!(EntryRow::PUBLISHED))]));
        s.action(format!("entryCreate{suffix}")).label(title.clone()).icon("plus").color(Color::Primary).modal(
            title,
            Some(body.into_node()),
            None,
        )
    }

    fn delete_action(&self, s: &S, key: &str, table: &str) -> ActionBuilder {
        let ui = ui_locale(s);
        let (site, key, table) = (self.site.clone(), key.to_string(), table.to_string());
        s.action(format!("{table}Delete"))
            .label(tr(ui, "collections.actions.delete"))
            .icon("trash")
            .color(Color::Danger)
            .confirm(
                tr(ui, "collections.actions.delete_title"),
                Some(&*tr(ui, "collections.rust.it_disappears_from_every_block")),
            )
            .on_row(move |ctx: RowCtx<RowKey>| {
                let (site, key, table) = (site.clone(), key.clone(), table.clone());
                async move {
                    let id = ctx
                        .row
                        .map(|r| r.id)
                        .ok_or_else(|| AdminError::not_found(tr(ui, "collections.rust.no_entry")))?;
                    // Only an entry of this table's collection.
                    if let Some(entry) = site.store.entry(id).await.map_err(internal)?.filter(|e| e.collection == key) {
                        site.store.delete_entry(entry.id).await.map_err(internal)?;
                    }
                    Ok(Effects::new().notify(tr(ui, "common.rust.deleted")).refresh_table(table))
                }
            })
    }
}

/// The entry form's fields, the same in the "New" modal and the entry editor: the
/// collection's fields under their own names, each as its field type shows it in an editor
/// (a `pages` field searches pages), then the status switch.
async fn entry_fields(s: &S, collection: &dyn AnyCollection, editor: &EditorContext) -> Node {
    let ui = ui_locale(s);
    let mut fields = Vec::new();
    for field in collection.fields(s) {
        fields.push(editor.field(field).await);
    }
    let status = s.select("status").label(tr(ui, "collections.columns.status")).required().options([
        FieldOption::new(EntryRow::PUBLISHED, tr(ui, "collections.status.published")),
        FieldOption::new(EntryRow::DRAFT, tr(ui, "collections.status.draft")),
    ]);
    s.stack((s.stack(fields), status))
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
        let ui = ui_locale(s);
        let key = s.ctx.param("collection").unwrap_or_default().to_string();
        let collection = self
            .site
            .registries
            .collections
            .get(&key)
            .ok_or_else(|| AdminError::not_found(tr(ui, "collections.rust.no_collection")))?;
        let id: i64 = s
            .ctx
            .param("entry")
            .and_then(|p| p.parse().ok())
            .ok_or_else(|| AdminError::not_found(tr(ui, "collections.rust.no_entry")))?;
        let entry = self.site.store.entry(id).await.map_err(internal)?.filter(|e| e.collection == key);
        let entry = entry.ok_or_else(|| AdminError::not_found(tr(ui, "collections.rust.no_entry")))?;
        let reload = Self::url(&s.ctx, &[("collection", &key), ("entry", &id)])?;
        let list = format!("{}?tab[{TABS}]={key}", CollectionsPage::url(&s.ctx, &[])?);

        let editor = EditorContext::new(&self.site, reload.clone()).await?;
        let fields = entry_fields(s, collection.as_ref(), &editor).await;
        let save = s.action("save").label(tr(ui, "collections.actions.save")).color(Color::Primary).submit();
        let back = s.action("back").label(tr(ui, "common.rust.back")).url(list);
        let heading = match entry.title.as_str() {
            "" => format!("{} · #{id}", collection.label()),
            title => format!("{} · {title}", collection.label()),
        };
        let site = self.site.clone();
        let form = s
            .form(
                "entryEditor",
                (s.number("lock_version").into_node().meta_entry("hidden", true), fields, s.actions_row([back, save])),
            )
            .record(EntryForm::record(&entry))
            .on_submit(move |ctx: FormSubmitCtx| {
                let (site, key, target, entry, reload) =
                    (site.clone(), key.clone(), collection.clone(), entry.clone(), reload.clone());
                async move {
                    let form = EntryForm { site: &site, key: &key, collection: target };
                    if !form.update(&entry, &ctx.data, now()).await.map_err(internal)? {
                        return Ok(Effects::new().notify_level(
                            tr(ui, "collections.rust.someone_else_saved_this_entry"),
                            NotifyLevel::Error,
                        ));
                    }
                    Ok(Effects::new().notify(tr(ui, "common.rust.saved")).redirect(reload))
                }
            });
        Ok(s.stack((s.heading(heading), form)))
    }
}
