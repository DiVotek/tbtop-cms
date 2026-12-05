//! `/admin/cms/pages/{page}/edit`: the page editor. General and SEO tabs, one tab per
//! block, an "Add block" tab; save, add and remove write the page and reload the editor.
//! A port of the spike-sized part of PHP `PageEditPage` (no revisions, locking, subtypes or
//! slugs). Shared blocks: insert one, detach one, make an inline block shared. The block
//! tabs also edit a layout's block list ([`Target::Area`]).

pub(in crate::admin) mod blocks;
mod form;

use crate::admin::{tr, ui_locale};
use std::collections::HashMap;

use serde_json::{Map, Value, json};
use tbtop_admin::prelude::*;

use super::EditorContext;
use crate::admin::shared_blocks::kind_label;
use crate::site::Site;
use crate::store::{LayoutWrite, PageRow, SharedBlockRow};

pub struct PageEditPage {
    pub(super) site: Site,
}

#[async_trait]
impl Page for PageEditPage {
    fn path(&self) -> &str {
        "cms/pages/{page}/edit"
    }

    fn title(&self) -> &str {
        "Edit page"
    }

    async fn structure(&self, s: &S) -> Result<Node, AdminError> {
        let ui = ui_locale(s);
        let id: i64 = s
            .ctx
            .param("page")
            .and_then(|p| p.parse().ok())
            .ok_or_else(|| AdminError::not_found(tr(ui, "pages.rust.no_page")))?;
        let page = self
            .site
            .store
            .page(id)
            .await
            .map_err(internal)?
            .ok_or_else(|| AdminError::not_found(tr(ui, "pages.rust.no_page")))?;
        let registered = self.site.registries.page_types.get(&page.page_type);
        let page_type = registered.as_ref().map(|t| t.page_type.as_ref());
        let rows = blocks::rows(page.content.as_ref());
        let reload = Self::url(&s.ctx, &[("page", &id)])?;

        let fields = EditorContext::new(&self.site, reload.clone()).await?;

        let editor = Editor {
            site: self.site.clone(),
            target: Target::Page(Box::new(page.clone())),
            reload: reload.clone(),
            locale: s.ctx.locale.clone(),
        };
        let mut tabs = vec![form::general(s, page_type), form::seo(s)];
        tabs.extend(editor.block_tabs(s, &rows, &fields).await?);

        let save = s.action("save").label(tr(ui, "pages.actions.save")).color(Color::Primary).submit();
        let form = s
            .form("pageEditor", (s.tabs().tabs(tabs), s.actions_row([save])))
            .record(form::record(&page, page_type, &self.site.registries))
            .on_submit(move |ctx: FormSubmitCtx| {
                let editor = editor.clone();
                async move { editor.save(&ctx.data, None).await }
            });
        let name = page
            .translations("name")
            .values()
            .find_map(Value::as_str)
            .map_or_else(|| tr(ui, "pages.types.page"), str::to_string);
        Ok(s.stack((s.heading(name), form)))
    }
}

/// What the block tabs edit.
#[derive(Clone)]
pub(in crate::admin) enum Target {
    Page(Box<PageRow>),
    /// A layout's block list field, stored in the `tbtop_layouts` row `slot`.
    Area {
        slot: String,
        label: String,
        content: Option<Value>,
    },
}

/// What the save, add and remove handlers share: they all write the target and reload.
#[derive(Clone)]
pub(in crate::admin) struct Editor {
    pub(in crate::admin) site: Site,
    pub(in crate::admin) target: Target,
    pub(in crate::admin) reload: String,
    /// The panel's locale, for the save notices.
    pub(in crate::admin) locale: String,
}

/// A change to the block list on top of the submitted values.
pub(in crate::admin) enum BlockChange {
    Add(String),
    AddShared(i64),
    Remove(String),
    /// The shared block's content copied into the row, which stops being a reference.
    Detach(String),
    /// The row's content moved to a new shared block, which the row then references.
    Share(String),
}

impl Editor {
    fn content(&self) -> Option<&Value> {
        match &self.target {
            Target::Page(page) => page.content.as_ref(),
            Target::Area { content, .. } => content.as_ref(),
        }
    }

    /// The block tabs of `rows` (the target's stored blocks) and the "Add block" tab.
    pub(in crate::admin) async fn block_tabs(
        &self,
        s: &S,
        rows: &[Map<String, Value>],
        fields: &EditorContext,
    ) -> Result<Vec<TabPanel>, AdminError> {
        let ui = ui_locale(s);
        let shared: Vec<SharedBlockRow> = self.site.store.shared_blocks().await.map_err(internal)?;
        let by_id: HashMap<i64, SharedBlockRow> = shared.iter().map(|b| (b.id, b.clone())).collect();
        let mut tabs = blocks::tabs(s, rows, fields, self, &by_id).await?;
        let mut add = vec![s.actions_row(self.add_actions(s)).into_node()];
        if !shared.is_empty() {
            add.push(
                s.display_text(tr(ui, "pages.rust.or_place_a_shared_block")).variant(TextVariant::Muted).into_node(),
            );
            add.push(
                s.actions_row(shared.iter().map(|b| self.add_shared_action(s, b)).collect::<Vec<_>>()).into_node(),
            );
        }
        tabs.push(s.tab("add_block", format!("+ {}", tr(ui, "pages.rust.add_block"))).schema(s.stack(add)));
        Ok(tabs)
    }

    pub(in crate::admin) async fn save(
        &self,
        data: &Map<String, Value>,
        change: Option<BlockChange>,
    ) -> Result<Effects, AdminError> {
        let registries = &self.site.registries;
        let mut content = blocks::apply(&blocks::rows(self.content()), data, registries);
        let message = match change {
            None => crate::lang::t(&self.locale, "common.rust.saved"),
            Some(BlockChange::Add(kind)) => {
                content.push(blocks::new_row(&kind, &content));
                crate::lang::t(&self.locale, "pages.rust.block_added")
            }
            Some(BlockChange::Remove(id)) => {
                content.retain(|row| row.get("id").and_then(Value::as_str) != Some(id.as_str()));
                crate::lang::t(&self.locale, "pages.rust.block_removed")
            }
            Some(BlockChange::AddShared(shared)) => {
                let Some(shared) = self.site.store.shared_block(shared).await.map_err(internal)? else {
                    return Ok(Effects::new().notify_level(
                        crate::lang::t(&self.locale, "pages.rust.that_shared_block_is_gone"),
                        NotifyLevel::Error,
                    ));
                };
                content.push(blocks::new_shared_row(&shared, &content));
                crate::lang::t(&self.locale, "pages.rust.shared_block_placed")
            }
            Some(BlockChange::Detach(id)) => {
                let Some(row) = content.iter_mut().find(|r| r.get("id").and_then(Value::as_str) == Some(id.as_str()))
                else {
                    return Ok(Effects::new().redirect(self.reload.clone()));
                };
                let source = match crate::store::shared_ref(row) {
                    Some(shared) => self.site.store.shared_block(shared).await.map_err(internal)?,
                    None => None,
                };
                let row = row.as_object_mut().expect("block rows are objects");
                row.remove("shared");
                row.insert("data".into(), Value::Object(source.map(|s| s.data).unwrap_or_default()));
                crate::lang::t(&self.locale, "pages.rust.detached_this_copy_is_edited")
            }
            Some(BlockChange::Share(id)) => {
                let Some(row) = content.iter_mut().find(|r| r.get("id").and_then(Value::as_str) == Some(id.as_str()))
                else {
                    return Ok(Effects::new().redirect(self.reload.clone()));
                };
                let kind = row.get("kind").and_then(Value::as_str).unwrap_or_default().to_string();
                let data = row.get("data").and_then(Value::as_object).cloned().unwrap_or_default();
                let name = format!("{} ({})", kind_label(&self.site, &kind), self.target_name());
                let shared = SharedBlockRow { name, kind, data, ..SharedBlockRow::default() };
                let now = laravel::now().timestamp().as_second();
                let shared = self.site.store.insert_shared_block(&shared, now).await.map_err(internal)?;
                let row = row.as_object_mut().expect("block rows are objects");
                row.remove("data");
                row.insert("shared".into(), json!(shared));
                crate::lang::t(&self.locale, "pages.rust.shared_edit_it_on_its")
            }
        };
        let now = laravel::now().timestamp().as_second();
        match &self.target {
            Target::Page(page) => {
                let changes = form::changes(data, page, content);
                self.site.store.save_page(page.id, &changes, now).await.map_err(internal)?;
            }
            Target::Area { slot, .. } => {
                let write = LayoutWrite::Content(Value::Array(content));
                self.site.store.save_layout(slot, write, now).await.map_err(internal)?;
            }
        }
        Ok(Effects::new().notify(message).redirect(self.reload.clone()))
    }

    fn add_actions(&self, s: &S) -> Vec<ActionBuilder> {
        let registries = &self.site.registries;
        registries
            .blocks
            .keys()
            .into_iter()
            .map(|kind| {
                let label =
                    registries.blocks.get(&kind).and_then(|b| b.label().map(str::to_string)).unwrap_or(kind.clone());
                let editor = self.clone();
                s.action(format!("addBlock_{kind}")).label(label).icon("plus").on_form(move |ctx: ActionCtx| {
                    let (editor, kind) = (editor.clone(), kind.clone());
                    async move { editor.save(&ctx.form, Some(BlockChange::Add(kind))).await }
                })
            })
            .collect()
    }

    /// The page's name or the area's label: what "Make shared" names the new block after.
    fn target_name(&self) -> String {
        match &self.target {
            Target::Page(page) => {
                page.translations("name").values().find_map(Value::as_str).unwrap_or("page").to_string()
            }
            Target::Area { label, .. } => label.clone(),
        }
    }

    fn add_shared_action(&self, s: &S, block: &SharedBlockRow) -> ActionBuilder {
        let (editor, shared) = (self.clone(), block.id);
        s.action(format!("addShared_{shared}")).label(block.name.clone()).icon("copy").on_form(move |ctx: ActionCtx| {
            let editor = editor.clone();
            async move { editor.save(&ctx.form, Some(BlockChange::AddShared(shared))).await }
        })
    }

    fn detach_action(&self, s: &S, id: &str) -> ActionBuilder {
        let ui = ui_locale(s);
        let (editor, id) = (self.clone(), id.to_string());
        s.action(format!("detachShared_{id}"))
            .label(tr(ui, "shared-blocks.reference.detach"))
            .confirm(tr(ui, "pages.rust.detach_this_block"), Some(&*tr(ui, "pages.rust.this_place_gets_its_own")))
            .on_form(move |ctx: ActionCtx| {
                let (editor, id) = (editor.clone(), id.clone());
                async move { editor.save(&ctx.form, Some(BlockChange::Detach(id))).await }
            })
    }

    fn share_action(&self, s: &S, id: &str) -> ActionBuilder {
        let ui = ui_locale(s);
        let (editor, id) = (self.clone(), id.to_string());
        s.action(format!("shareBlock_{id}"))
            .label(tr(ui, "shared-blocks.share.action"))
            .icon("copy")
            .color(Color::Primary)
            .outlined()
            .confirm(tr(ui, "shared-blocks.share.title"), Some(&*tr(ui, "pages.rust.its_content_moves_to_a")))
            .on_form(move |ctx: ActionCtx| {
                let (editor, id) = (editor.clone(), id.clone());
                async move { editor.save(&ctx.form, Some(BlockChange::Share(id))).await }
            })
    }

    fn remove_action(&self, s: &S, id: &str) -> ActionBuilder {
        let ui = ui_locale(s);
        let editor = self.clone();
        let id = id.to_string();
        s.action(format!("removeBlock_{id}"))
            .label(tr(ui, "pages.blocks.remove"))
            .color(Color::Danger)
            .confirm(
                tr(ui, "pages.rust.remove_this_block"),
                Some(&*tr(ui, "pages.rust.unsaved_changes_here_are_saved")),
            )
            .on_form(move |ctx: ActionCtx| {
                let (editor, id) = (editor.clone(), id.clone());
                async move { editor.save(&ctx.form, Some(BlockChange::Remove(id))).await }
            })
    }
}

fn internal(e: impl std::error::Error + Send + Sync + 'static) -> AdminError {
    AdminError::internal(e)
}
