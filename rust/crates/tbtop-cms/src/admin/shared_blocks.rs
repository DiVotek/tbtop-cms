//! `/admin/cms/shared-blocks`: shared blocks as cards (name, kind, where they are placed,
//! edit, delete when unused) and a create modal; `/admin/cms/shared-blocks/{shared}/edit`:
//! the block's own form, saved with optimistic locking, and the pages and layouts that place
//! it. A port of PHP `SharedBlocksPage`, `SharedBlockEditPage` and `SharedBlockForm` (cards
//! without the HTML preview, no audit).

use crate::admin::{tr, ui_locale};
use std::collections::HashMap;

use serde_json::{Map, Value, json};
use tbtop_admin::prelude::*;

use super::{EditorContext, LayoutAreaEditPage, PageEditPage};
use crate::site::Site;
use crate::store::{SharedBlockRow, SharedPlacement};

/// The block's fields are renamed `data_{field}` on the edit form, clear of `name`.
const PREFIX: &str = "data_";

pub struct SharedBlocksPage {
    pub(in crate::admin) site: Site,
}

pub struct SharedBlockEditPage {
    pub(in crate::admin) site: Site,
}

fn internal(e: impl std::error::Error + Send + Sync + 'static) -> AdminError {
    AdminError::internal(e)
}

fn now() -> i64 {
    laravel::now().timestamp().as_second()
}

/// A block kind's label, else the kind.
pub(in crate::admin) fn kind_label(site: &Site, kind: &str) -> String {
    site.registries.blocks.get(kind).and_then(|b| b.label().map(str::to_string)).unwrap_or_else(|| kind.to_string())
}

/// How many pages and layouts place each shared block.
fn usage_counts(placements: &[SharedPlacement]) -> HashMap<i64, usize> {
    let mut counts = HashMap::new();
    for placement in placements {
        *counts.entry(placement.shared()).or_insert(0) += 1;
    }
    counts
}

#[async_trait]
impl Page for SharedBlocksPage {
    fn path(&self) -> &str {
        "cms/shared-blocks"
    }

    fn title(&self) -> &str {
        "Shared blocks"
    }

    fn nav_group(&self) -> Option<&str> {
        Some("Design")
    }

    fn icon(&self) -> Option<&str> {
        Some("copy")
    }

    fn nav_sort(&self) -> i32 {
        45
    }

    async fn structure(&self, s: &S) -> Result<Node, AdminError> {
        let ui = ui_locale(s);
        let edit = SharedBlockEditPage::url(&s.ctx, &[("shared", &"__id__")])?;
        let list = Self::url(&s.ctx, &[])?;
        let blocks = self.site.store.shared_blocks().await.map_err(internal)?;
        let header = s.flex().justify(Justify::End).schema((s.spacer(), self.create_action(s, &edit)));
        if blocks.is_empty() {
            let empty = s
                .display_alert(tr(ui, "shared-blocks.rust.make_a_block_once_and"))
                .title(tr(ui, "shared-blocks.empty.title"));
            return Ok(s.stack((header, empty)));
        }
        let usage = usage_counts(&self.site.store.shared_placements().await.map_err(internal)?);
        let cards: Vec<Node> = blocks
            .iter()
            .map(|block| self.card(s, block, usage.get(&block.id).copied().unwrap_or(0), &edit, &list))
            .collect();
        Ok(s.stack((
            s.display_text(tr(ui, "shared-blocks.rust.blocks_placed_by_reference_edit")).variant(TextVariant::Muted),
            header,
            s.grid(3).gap(4).schema(cards),
        )))
    }
}

impl SharedBlocksPage {
    fn card(&self, s: &S, block: &SharedBlockRow, uses: usize, edit: &str, list: &str) -> Node {
        let ui = ui_locale(s);
        let placed = crate::lang::choice(ui, "shared-blocks.usage_count", i64::try_from(uses).unwrap_or(i64::MAX), &[]);
        let open = s
            .action(format!("sharedBlockEdit_{}", block.id))
            .label(tr(ui, "shared-blocks.actions.edit"))
            .icon("pencil")
            .url(edit.replace("__id__", &block.id.to_string()));
        let mut actions = vec![open];
        if uses == 0 {
            actions.push(self.delete_action(s, block.id, list));
        }
        s.section()
            .title(block.name.clone())
            .description(kind_label(&self.site, &block.kind))
            .schema((s.display_text(placed).variant(TextVariant::Muted), s.actions_row(actions)))
            .into_node()
    }

    fn create_action(&self, s: &S, edit: &str) -> ActionBuilder {
        let ui = ui_locale(s);
        let (site, edit) = (self.site.clone(), edit.to_string());
        let create = s
            .action("sharedBlockCreateSave")
            .label(tr(ui, "shared-blocks.actions.create"))
            .color(Color::Primary)
            .on_form(move |ctx: ActionCtx| {
                let (site, edit) = (site.clone(), edit.clone());
                async move {
                    let name = ctx.form.get("name").and_then(Value::as_str).unwrap_or_default().trim().to_string();
                    let kind = ctx.form.get("kind").and_then(Value::as_str).unwrap_or_default().to_string();
                    if name.is_empty() || name.chars().count() > 255 {
                        return Ok(Effects::new().halt_modal(tr(ui, "shared-blocks.rust.name_too_long")));
                    }
                    if !site.registries.blocks.has(&kind) {
                        return Ok(Effects::new().halt_modal(tr(ui, "shared-blocks.rust.pick_a_block_type")));
                    }
                    let row = SharedBlockRow { name, kind, ..SharedBlockRow::default() };
                    let id = site.store.insert_shared_block(&row, now()).await.map_err(internal)?;
                    Ok(Effects::new().close_modal().redirect(edit.replace("__id__", &id.to_string())))
                }
            });
        let cancel = s
            .action("sharedBlockCreateCancel")
            .label(tr(ui, "common.actions.cancel"))
            .on_click(|_| async { Ok(Effects::new().close_modal()) });
        let mut kinds: Vec<FieldOption> = self
            .site
            .registries
            .blocks
            .keys()
            .into_iter()
            .map(|k| FieldOption::new(k.clone(), kind_label(&self.site, &k)))
            .collect();
        kinds.sort_by_key(|o| o.label.clone());
        let body = s.form(
            "sharedBlockCreate",
            (
                s.text("name").label(tr(ui, "shared-blocks.fields.name")).required(),
                s.select("kind").label(tr(ui, "shared-blocks.fields.kind")).required().options(kinds),
                s.flex().justify(Justify::End).gap(2).schema((s.spacer(), cancel, create)),
            ),
        );
        s.action("sharedBlockCreate")
            .label(tr(ui, "shared-blocks.actions.new"))
            .icon("plus")
            .color(Color::Primary)
            .modal(tr(ui, "shared-blocks.actions.new"), Some(body.into_node()), None)
    }

    fn delete_action(&self, s: &S, id: i64, list: &str) -> ActionBuilder {
        let ui = ui_locale(s);
        let (site, list) = (self.site.clone(), list.to_string());
        s.action(format!("sharedBlockDelete_{id}"))
            .label(tr(ui, "shared-blocks.actions.delete"))
            .icon("trash")
            .color(Color::Danger)
            .confirm(
                tr(ui, "shared-blocks.rust.delete_this_shared_block"),
                Some(&*tr(ui, "shared-blocks.rust.it_is_not_placed_anywhere")),
            )
            .on_click(move |_| {
                let (site, list) = (site.clone(), list.clone());
                async move {
                    let placements = site.store.shared_placements().await.map_err(internal)?;
                    let uses = placements.iter().filter(|p| p.shared() == id).count();
                    if uses > 0 {
                        let count = i64::try_from(uses).unwrap_or(i64::MAX);
                        let message = crate::lang::choice(ui, "shared-blocks.actions.delete_in_use", count, &[]);
                        return Ok(Effects::new().notify_level(message, NotifyLevel::Error));
                    }
                    site.store.delete_shared_block(id).await.map_err(internal)?;
                    Ok(Effects::new().notify(tr(ui, "common.rust.deleted")).redirect(list))
                }
            })
    }
}

/// The form's starting values: the name, the lock and the block's fields renamed.
fn record(block: &SharedBlockRow, site: &Site) -> Map<String, Value> {
    let mut values = Map::new();
    values.insert("name".into(), json!(block.name));
    values.insert("lock_version".into(), json!(block.lock_version));
    let Some(kind) = site.registries.blocks.get(&block.kind) else { return values };
    for field in kind.form(&S::new()) {
        if let Some(value) = block.data.get(field.name()) {
            values.insert(format!("{PREFIX}{}", field.name()), value.clone());
        }
    }
    values
}

/// The saved row: the posted name and fields over `block`; an unregistered kind keeps its
/// data. `None` when the name is blank.
fn saved(block: &SharedBlockRow, form: &Map<String, Value>, site: &Site) -> Option<SharedBlockRow> {
    let name = form.get("name").and_then(Value::as_str).map(str::trim).filter(|n| !n.is_empty())?;
    let mut data = block.data.clone();
    if let Some(kind) = site.registries.blocks.get(&block.kind) {
        data = Map::new();
        for field in kind.form(&S::new()) {
            if let Some(value) = form.get(&format!("{PREFIX}{}", field.name())) {
                data.insert(field.name().to_string(), value.clone());
            }
        }
    }
    let lock_version = form.get("lock_version").and_then(|v| v.as_i64().or_else(|| v.as_str()?.parse().ok()));
    Some(SharedBlockRow {
        name: name.chars().take(255).collect(),
        data,
        lock_version: lock_version.unwrap_or(block.lock_version),
        ..block.clone()
    })
}

/// A page name in any locale.
fn page_name(name: Option<&Value>, id: i64) -> String {
    let text = match name {
        Some(Value::Object(by_locale)) => by_locale.values().find_map(Value::as_str).map(str::to_string),
        Some(Value::String(text)) => Some(text.clone()),
        _ => None,
    };
    text.filter(|t| !t.trim().is_empty()).unwrap_or_else(|| format!("Page #{id}"))
}

#[async_trait]
impl Page for SharedBlockEditPage {
    fn path(&self) -> &str {
        "cms/shared-blocks/{shared}/edit"
    }

    fn title(&self) -> &str {
        "Edit shared block"
    }

    async fn structure(&self, s: &S) -> Result<Node, AdminError> {
        let ui = ui_locale(s);
        let id: i64 = s
            .ctx
            .param("shared")
            .and_then(|p| p.parse().ok())
            .ok_or_else(|| AdminError::not_found(tr(ui, "shared-blocks.rust.no_shared_block")))?;
        let block = self.site.store.shared_block(id).await.map_err(internal)?;
        let block = block.ok_or_else(|| AdminError::not_found(tr(ui, "shared-blocks.rust.no_shared_block")))?;
        let reload = Self::url(&s.ctx, &[("shared", &id)])?;
        let list = SharedBlocksPage::url(&s.ctx, &[])?;

        let editor = EditorContext::new(&self.site, reload.clone()).await?;
        let mut fields = Vec::new();
        if let Some(kind) = self.site.registries.blocks.get(&block.kind) {
            for field in kind.form(s) {
                let name = format!("{PREFIX}{}", field.name());
                fields.push(editor.field(field.renamed(name)).await);
            }
        }
        let placements = self.site.store.shared_placements().await.map_err(internal)?;
        let usage = self.usage(s, &placements, id)?;
        let save = s.action("save").label(tr(ui, "shared-blocks.actions.save")).color(Color::Primary).submit();
        let back = s.action("back").label(tr(ui, "common.rust.back")).url(list);
        let site = self.site.clone();
        let stored = block.clone();
        let form = s
            .form(
                "sharedBlockEditor",
                (
                    s.number("lock_version").into_node().meta_entry("hidden", true),
                    s.text("name").label(tr(ui, "shared-blocks.fields.name")).required(),
                    s.stack(fields),
                    s.actions_row([back, save]),
                ),
            )
            .record(record(&block, &self.site))
            .on_submit(move |ctx: FormSubmitCtx| {
                let (site, stored, reload) = (site.clone(), stored.clone(), reload.clone());
                async move {
                    let Some(row) = saved(&stored, &ctx.data, &site) else {
                        return Ok(Effects::new()
                            .notify_level(tr(ui, "shared-blocks.rust.give_the_block_a_name"), NotifyLevel::Error));
                    };
                    if !site.store.update_shared_block(&row, now()).await.map_err(internal)? {
                        return Ok(Effects::new().notify_level(
                            tr(ui, "shared-blocks.rust.someone_else_saved_this_block"),
                            NotifyLevel::Error,
                        ));
                    }
                    Ok(Effects::new().notify(tr(ui, "common.rust.saved")).redirect(reload))
                }
            });
        let heading = format!("{} · {}", block.name, kind_label(&self.site, &block.kind));
        Ok(s.stack((s.heading(heading), form, usage)))
    }
}

impl SharedBlockEditPage {
    /// Where the block is placed: pages link to their editor.
    fn usage(&self, s: &S, placements: &[SharedPlacement], id: i64) -> Result<Node, AdminError> {
        let ui = ui_locale(s);
        let mut items = Vec::new();
        for placement in placements.iter().filter(|p| p.shared() == id) {
            items.push(match placement {
                SharedPlacement::Page { id: page, name, .. } => {
                    let url = PageEditPage::url(&s.ctx, &[("page", page)])?;
                    let link =
                        s.action(format!("usagePage_{page}")).label(page_name(name.as_ref(), *page)).link().url(url);
                    s.actions_row([link]).into_node()
                }
                SharedPlacement::Layout { slot, .. } => match slot.split_once('.') {
                    Some((layout, area)) => {
                        let url = LayoutAreaEditPage::url(&s.ctx, &[("layout", &layout), ("area", &area)])?;
                        let name = self
                            .site
                            .registries
                            .layouts
                            .get(layout)
                            .map_or(layout.to_string(), |l| l.label().to_string());
                        let label = format!("{} {name} · {area}", tr(ui, "shared-blocks.containers.layout"));
                        s.actions_row([s.action(format!("usageLayout_{layout}_{area}")).label(label).link().url(url)])
                            .into_node()
                    }
                    None => {
                        s.display_text(format!("{}: {slot}", tr(ui, "shared-blocks.containers.layout"))).into_node()
                    }
                },
            });
        }
        let section = s.section().title(tr(ui, "shared-blocks.rust.placed_on"));
        Ok(match items.is_empty() {
            true => section.description(tr(ui, "shared-blocks.rust.nowhere_yet")).into_node(),
            false => section.schema(s.stack(items)).into_node(),
        })
    }
}
