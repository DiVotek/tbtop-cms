//! `/admin/cms/shared-blocks`: shared blocks as cards (name, kind, where they are placed,
//! edit, delete when unused) and a create modal; `/admin/cms/shared-blocks/{shared}/edit`:
//! the block's own form, saved with optimistic locking, and the pages and layouts that place
//! it. A port of PHP `SharedBlocksPage`, `SharedBlockEditPage` and `SharedBlockForm` (cards
//! without the HTML preview, no audit).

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
        let edit = SharedBlockEditPage::url(&s.ctx, &[("shared", &"__id__")])?;
        let list = Self::url(&s.ctx, &[])?;
        let blocks = self.site.store.shared_blocks().await.map_err(internal)?;
        let header = s.flex().justify(Justify::End).schema((s.spacer(), self.create_action(s, &edit)));
        if blocks.is_empty() {
            let empty = s
                .display_alert("Make a block once and place it on many pages: an edit here shows everywhere.")
                .title("No shared blocks yet");
            return Ok(s.stack((header, empty)));
        }
        let usage = usage_counts(&self.site.store.shared_placements().await.map_err(internal)?);
        let cards: Vec<Node> = blocks
            .iter()
            .map(|block| self.card(s, block, usage.get(&block.id).copied().unwrap_or(0), &edit, &list))
            .collect();
        Ok(s.stack((
            s.display_text("Blocks placed by reference: edit one here and every page that places it changes.")
                .variant(TextVariant::Muted),
            header,
            s.grid(3).gap(4).schema(cards),
        )))
    }
}

impl SharedBlocksPage {
    fn card(&self, s: &S, block: &SharedBlockRow, uses: usize, edit: &str, list: &str) -> Node {
        let placed = match uses {
            0 => "Not placed anywhere".to_string(),
            1 => "Placed once".to_string(),
            n => format!("Placed {n} times"),
        };
        let open = s
            .action(format!("sharedBlockEdit_{}", block.id))
            .label("Edit")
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
        let (site, edit) = (self.site.clone(), edit.to_string());
        let create =
            s.action("sharedBlockCreateSave").label("Create").color(Color::Primary).on_form(move |ctx: ActionCtx| {
                let (site, edit) = (site.clone(), edit.clone());
                async move {
                    let name = ctx.form.get("name").and_then(Value::as_str).unwrap_or_default().trim().to_string();
                    let kind = ctx.form.get("kind").and_then(Value::as_str).unwrap_or_default().to_string();
                    if name.is_empty() || name.chars().count() > 255 {
                        return Ok(Effects::new().halt_modal("Give the block a name of at most 255 characters."));
                    }
                    if !site.registries.blocks.has(&kind) {
                        return Ok(Effects::new().halt_modal("Pick a block type."));
                    }
                    let row = SharedBlockRow { name, kind, ..SharedBlockRow::default() };
                    let id = site.store.insert_shared_block(&row, now()).await.map_err(internal)?;
                    Ok(Effects::new().close_modal().redirect(edit.replace("__id__", &id.to_string())))
                }
            });
        let cancel = s
            .action("sharedBlockCreateCancel")
            .label("Cancel")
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
                s.text("name").label("Name").required(),
                s.select("kind").label("Block type").required().options(kinds),
                s.flex().justify(Justify::End).gap(2).schema((s.spacer(), cancel, create)),
            ),
        );
        s.action("sharedBlockCreate").label("New shared block").icon("plus").color(Color::Primary).modal(
            "New shared block",
            Some(body.into_node()),
            None,
        )
    }

    fn delete_action(&self, s: &S, id: i64, list: &str) -> ActionBuilder {
        let (site, list) = (self.site.clone(), list.to_string());
        s.action(format!("sharedBlockDelete_{id}"))
            .label("Delete")
            .icon("trash")
            .color(Color::Danger)
            .confirm("Delete this shared block?", Some("It is not placed anywhere. This cannot be undone."))
            .on_click(move |_| {
                let (site, list) = (site.clone(), list.clone());
                async move {
                    let placements = site.store.shared_placements().await.map_err(internal)?;
                    let uses = placements.iter().filter(|p| p.shared() == id).count();
                    if uses > 0 {
                        let message = format!("Placed {uses} time(s): detach it there first.");
                        return Ok(Effects::new().notify_level(message, NotifyLevel::Error));
                    }
                    site.store.delete_shared_block(id).await.map_err(internal)?;
                    Ok(Effects::new().notify("Deleted.").redirect(list))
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
        let id: i64 = s
            .ctx
            .param("shared")
            .and_then(|p| p.parse().ok())
            .ok_or_else(|| AdminError::not_found("No shared block."))?;
        let block = self.site.store.shared_block(id).await.map_err(internal)?;
        let block = block.ok_or_else(|| AdminError::not_found("No shared block."))?;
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
        let save = s.action("save").label("Save").color(Color::Primary).submit();
        let back = s.action("back").label("Back").url(list);
        let site = self.site.clone();
        let stored = block.clone();
        let form = s
            .form(
                "sharedBlockEditor",
                (
                    s.number("lock_version").into_node().meta_entry("hidden", true),
                    s.text("name").label("Name").required(),
                    s.stack(fields),
                    s.actions_row([back, save]),
                ),
            )
            .record(record(&block, &self.site))
            .on_submit(move |ctx: FormSubmitCtx| {
                let (site, stored, reload) = (site.clone(), stored.clone(), reload.clone());
                async move {
                    let Some(row) = saved(&stored, &ctx.data, &site) else {
                        return Ok(Effects::new().notify_level("Give the block a name.", NotifyLevel::Error));
                    };
                    if !site.store.update_shared_block(&row, now()).await.map_err(internal)? {
                        return Ok(Effects::new().notify_level(
                            "Someone else saved this block. Reload to see their changes.",
                            NotifyLevel::Error,
                        ));
                    }
                    Ok(Effects::new().notify("Saved.").redirect(reload))
                }
            });
        let heading = format!("{} · {}", block.name, kind_label(&self.site, &block.kind));
        Ok(s.stack((s.heading(heading), form, usage)))
    }
}

impl SharedBlockEditPage {
    /// Where the block is placed: pages link to their editor.
    fn usage(&self, s: &S, placements: &[SharedPlacement], id: i64) -> Result<Node, AdminError> {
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
                        let label = format!("Layout {name} · {area}");
                        s.actions_row([s.action(format!("usageLayout_{layout}_{area}")).label(label).link().url(url)])
                            .into_node()
                    }
                    None => s.display_text(format!("Layout: {slot}")).into_node(),
                },
            });
        }
        let section = s.section().title("Placed on");
        Ok(match items.is_empty() {
            true => section
                .description("Nowhere yet: add it from a page's or a layout area's \"+ Add block\" tab.")
                .into_node(),
            false => section.schema(s.stack(items)).into_node(),
        })
    }
}
