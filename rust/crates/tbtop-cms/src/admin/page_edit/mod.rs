//! `/admin/cms/pages/{page}/edit`: the page editor. General and SEO tabs, one tab per
//! block, an "Add block" tab; save, add and remove write the page and reload the editor.
//! A port of the spike-sized part of PHP `PageEditPage` (no revisions, locking, subtypes or
//! slugs). Shared blocks: insert one, detach one, make an inline block shared.

mod blocks;
mod form;

use std::collections::HashMap;

use serde_json::{Map, Value, json};
use tbtop_admin::prelude::*;

use super::EditorContext;
use crate::admin::shared_blocks::kind_label;
use crate::site::Site;
use crate::store::{PageRow, SharedBlockRow};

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
        let id: i64 =
            s.ctx.param("page").and_then(|p| p.parse().ok()).ok_or_else(|| AdminError::not_found("No page."))?;
        let page =
            self.site.store.page(id).await.map_err(internal)?.ok_or_else(|| AdminError::not_found("No page."))?;
        let registered = self.site.registries.page_types.get(&page.page_type);
        let page_type = registered.as_ref().map(|t| t.page_type.as_ref());
        let rows = blocks::rows(page.content.as_ref());
        let reload = Self::url(&s.ctx, &[("page", &id)])?;

        let fields = EditorContext::new(&self.site, reload.clone()).await?;

        let editor = Editor { site: self.site.clone(), page: page.clone(), reload: reload.clone() };
        let shared: Vec<SharedBlockRow> = self.site.store.shared_blocks().await.map_err(internal)?;
        let by_id: HashMap<i64, SharedBlockRow> = shared.iter().map(|b| (b.id, b.clone())).collect();
        let mut tabs = vec![form::general(s, page_type), form::seo(s)];
        tabs.extend(blocks::tabs(s, &rows, &fields, &editor, &by_id).await?);
        let mut add = vec![s.actions_row(editor.add_actions(s)).into_node()];
        if !shared.is_empty() {
            add.push(s.display_text("Or place a shared block:").variant(TextVariant::Muted).into_node());
            add.push(
                s.actions_row(shared.iter().map(|b| editor.add_shared_action(s, b)).collect::<Vec<_>>()).into_node(),
            );
        }
        tabs.push(s.tab("add_block", "+ Add block").schema(s.stack(add)));

        let save = s.action("save").label("Save").color(Color::Primary).submit();
        let form = s
            .form("pageEditor", (s.tabs().tabs(tabs), s.actions_row([save])))
            .record(form::record(&page, page_type, &self.site.registries))
            .on_submit(move |ctx: FormSubmitCtx| {
                let editor = editor.clone();
                async move { editor.save(&ctx.data, None).await }
            });
        let name = page.translations("name").values().find_map(Value::as_str).unwrap_or("Page").to_string();
        Ok(s.stack((s.heading(name), form)))
    }
}

/// What the save, add and remove handlers share: they all write the page and reload.
#[derive(Clone)]
struct Editor {
    site: Site,
    page: PageRow,
    reload: String,
}

/// A change to the block list on top of the submitted values.
enum BlockChange {
    Add(String),
    AddShared(i64),
    Remove(String),
    /// The shared block's content copied into the row, which stops being a reference.
    Detach(String),
    /// The row's content moved to a new shared block, which the row then references.
    Share(String),
}

impl Editor {
    async fn save(&self, data: &Map<String, Value>, change: Option<BlockChange>) -> Result<Effects, AdminError> {
        let registries = &self.site.registries;
        let mut content = blocks::apply(&blocks::rows(self.page.content.as_ref()), data, registries);
        let message = match change {
            None => "Saved.",
            Some(BlockChange::Add(kind)) => {
                content.push(blocks::new_row(&kind, &content));
                "Block added."
            }
            Some(BlockChange::Remove(id)) => {
                content.retain(|row| row.get("id").and_then(Value::as_str) != Some(id.as_str()));
                "Block removed."
            }
            Some(BlockChange::AddShared(shared)) => {
                let Some(shared) = self.site.store.shared_block(shared).await.map_err(internal)? else {
                    return Ok(Effects::new().notify_level("That shared block is gone.", NotifyLevel::Error));
                };
                content.push(blocks::new_shared_row(&shared, &content));
                "Shared block placed."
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
                "Detached: the block is this page's own now."
            }
            Some(BlockChange::Share(id)) => {
                let Some(row) = content.iter_mut().find(|r| r.get("id").and_then(Value::as_str) == Some(id.as_str()))
                else {
                    return Ok(Effects::new().redirect(self.reload.clone()));
                };
                let kind = row.get("kind").and_then(Value::as_str).unwrap_or_default().to_string();
                let data = row.get("data").and_then(Value::as_object).cloned().unwrap_or_default();
                let name = format!("{} ({})", kind_label(&self.site, &kind), self.page_name());
                let shared = SharedBlockRow { name, kind, data, ..SharedBlockRow::default() };
                let now = laravel::now().timestamp().as_second();
                let shared = self.site.store.insert_shared_block(&shared, now).await.map_err(internal)?;
                let row = row.as_object_mut().expect("block rows are objects");
                row.remove("data");
                row.insert("shared".into(), json!(shared));
                "Shared: edit it on its own page from now on."
            }
        };
        let changes = form::changes(data, &self.page, content);
        let now = laravel::now().timestamp().as_second();
        self.site.store.save_page(self.page.id, &changes, now).await.map_err(internal)?;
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

    fn page_name(&self) -> String {
        self.page.translations("name").values().find_map(Value::as_str).unwrap_or("page").to_string()
    }

    fn add_shared_action(&self, s: &S, block: &SharedBlockRow) -> ActionBuilder {
        let (editor, shared) = (self.clone(), block.id);
        s.action(format!("addShared_{shared}")).label(block.name.clone()).icon("copy").on_form(move |ctx: ActionCtx| {
            let editor = editor.clone();
            async move { editor.save(&ctx.form, Some(BlockChange::AddShared(shared))).await }
        })
    }

    fn detach_action(&self, s: &S, id: &str) -> ActionBuilder {
        let (editor, id) = (self.clone(), id.to_string());
        s.action(format!("detachShared_{id}"))
            .label("Detach")
            .confirm("Detach this block?", Some("The page gets its own copy; later edits to the shared block skip it."))
            .on_form(move |ctx: ActionCtx| {
                let (editor, id) = (editor.clone(), id.clone());
                async move { editor.save(&ctx.form, Some(BlockChange::Detach(id))).await }
            })
    }

    fn share_action(&self, s: &S, id: &str) -> ActionBuilder {
        let (editor, id) = (self.clone(), id.to_string());
        s.action(format!("shareBlock_{id}"))
            .label("Make shared")
            .icon("copy")
            .confirm(
                "Make this block shared?",
                Some("Its content moves to a new shared block that other pages can place."),
            )
            .on_form(move |ctx: ActionCtx| {
                let (editor, id) = (editor.clone(), id.clone());
                async move { editor.save(&ctx.form, Some(BlockChange::Share(id))).await }
            })
    }

    fn remove_action(&self, s: &S, id: &str) -> ActionBuilder {
        let editor = self.clone();
        let id = id.to_string();
        s.action(format!("removeBlock_{id}"))
            .label("Remove block")
            .color(Color::Danger)
            .confirm("Remove this block?", Some("Unsaved changes on the page are saved with it."))
            .on_form(move |ctx: ActionCtx| {
                let (editor, id) = (editor.clone(), id.clone());
                async move { editor.save(&ctx.form, Some(BlockChange::Remove(id))).await }
            })
    }
}

fn internal(e: impl std::error::Error + Send + Sync + 'static) -> AdminError {
    AdminError::internal(e)
}
