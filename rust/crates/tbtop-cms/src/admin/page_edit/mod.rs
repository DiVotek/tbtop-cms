//! `/admin/cms/pages/{page}/edit`: the page editor. General and SEO tabs, one tab per
//! block, an "Add block" tab; save, add and remove write the page and reload the editor.
//! A port of the spike-sized part of PHP `PageEditPage` (no revisions, locking, shared
//! blocks, subtypes or slugs).

mod blocks;
mod form;

use serde_json::{Map, Value};
use tbtop_admin::prelude::*;

use crate::site::Site;
use crate::store::PageRow;
use crate::{forms, links, page_refs};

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

        let languages = self.site.store.languages().await.map_err(internal)?;
        let locales: Vec<String> = languages.iter().map(|l| l.locale.clone()).collect();
        let default = languages.iter().find(|l| l.is_default).map_or("en", |l| l.locale.as_str());
        let wire = |field: FieldBuilder| match forms::info(&field).resolver.as_str() {
            links::KIND => links::editor_field(field, &self.site, &reload, &locales, default),
            page_refs::KIND => page_refs::editor_field(field, &self.site, default),
            _ => field,
        };

        let editor = Editor { site: self.site.clone(), page: page.clone(), reload: reload.clone() };
        let mut tabs = vec![form::general(s, page_type), form::seo(s)];
        tabs.extend(blocks::tabs(s, &rows, &self.site.registries, wire, |block| editor.remove_action(s, block)));
        tabs.push(s.tab("add_block", "+ Add block").schema(editor.add_actions(s)));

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
    Remove(String),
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
