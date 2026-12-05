//! `/admin/cms/redirects`: the redirects table, a create modal, an edit modal on row click
//! and delete. A port of PHP `RedirectsPage` (no "updated by" column: no users yet).

pub(in crate::admin) mod form;

use crate::admin::{tr, ui_locale};
use serde::Deserialize;
use serde_json::Value;
use tbtop_admin::prelude::*;

use crate::site::Site;

/// The redirects table's source name.
pub const REDIRECTS_SOURCE: &str = "cms_redirects";

pub struct RedirectsPage {
    pub(in crate::admin) site: Site,
}

/// The clicked row's key.
#[derive(Deserialize)]
struct RowKey {
    id: i64,
}

#[async_trait]
impl Page for RedirectsPage {
    fn path(&self) -> &str {
        "cms/redirects"
    }

    fn title(&self) -> &str {
        "Redirects"
    }

    fn nav_group(&self) -> Option<&str> {
        Some("Content")
    }

    fn icon(&self) -> Option<&str> {
        Some("corner-up-right")
    }

    fn nav_sort(&self) -> i32 {
        20
    }

    async fn structure(&self, s: &S) -> Result<Node, AdminError> {
        let ui = ui_locale(s);
        let locales = form::locale_options(s, &self.site).await?;
        let table = s
            .table(REDIRECTS_SOURCE)
            .source(crate::admin::driver::source("tbtop_redirects"))
            .driver(crate::admin::driver::sql())
            .columns([
                Column::new("from_path").label(tr(ui, "redirects.columns.from")).individually_searchable(),
                // PHP's formatters: `/` for the home page, "All locales", "301 Permanent" (in the
                // panel's locale).
                Column::new("to_path").label(tr(ui, "redirects.columns.to")).individually_searchable().format_using(
                    |v, _| match v.as_str() {
                        Some("") => Value::from("/"),
                        _ => v.clone(),
                    },
                ),
                Column::new("locale").label(tr(ui, "redirects.columns.locale")).format_using(|v, _| match v.as_str() {
                    None | Some("") => Value::from(tr(ui, "redirects.locale_all")),
                    _ => v.clone(),
                }),
                Column::new("status_code").label(tr(ui, "redirects.columns.status")).format_using(|v, _| {
                    match v.as_i64() {
                        Some(code @ (301 | 302)) => Value::from(form::status_label(ui, code)),
                        _ => v.clone(),
                    }
                }),
                Column::new("is_auto").label(tr(ui, "redirects.columns.auto")).kind("boolean"),
            ])
            .searchable(["from_path", "to_path"])
            .default_sort("from_path", SortDir::Asc)
            .empty_state(
                tr(ui, "redirects.empty.title"),
                Some(&*tr(ui, "redirects.empty.description")),
                Some("arrow-right"),
            )
            .header_actions([self.create_action(s, &locales)])
            .row_click("redirectEdit")
            .row_actions([self.edit_action(s, &locales), self.delete_action(s)]);
        Ok(s.stack((
            s.display_text(tr(ui, "redirects.rust.redirects_from_old_urls_to")).variant(TextVariant::Muted),
            table,
        )))
    }
}

impl RedirectsPage {
    fn create_action(&self, s: &S, locales: &[FieldOption]) -> ActionBuilder {
        let ui = ui_locale(s);
        let site = self.site.clone();
        let create =
            s.action("redirectCreateSave").label(tr(ui, "redirects.actions.create")).color(Color::Primary).on_form(
                move |ctx: ActionCtx| {
                    let site = site.clone();
                    async move { form::save(&site, &ctx.form, None, &tr(ui, "redirects.actions.created")).await }
                },
            );
        let body = s.form("redirectCreate", (form::fields(s, locales), footer(s, "redirectCreateCancel", create)));
        s.action("redirectCreate").label(tr(ui, "redirects.actions.new")).icon("plus").color(Color::Primary).modal(
            tr(ui, "redirects.actions.create_title"),
            Some(body.into_node()),
            None,
        )
    }

    /// Opened by a row click; no button of its own, as in PHP.
    fn edit_action(&self, s: &S, locales: &[FieldOption]) -> ActionBuilder {
        let ui = ui_locale(s);
        let (load, store) = (self.site.clone(), self.site.clone());
        let save = s.action("redirectEditSave").label(tr(ui, "redirects.actions.save")).color(Color::Primary).handle(
            move |ctx: ActionCtx<serde_json::Map<String, serde_json::Value>, RowKey>| {
                let site = store.clone();
                async move {
                    let id = ctx
                        .row
                        .map(|r| r.id)
                        .ok_or_else(|| AdminError::not_found(tr(ui, "redirects.rust.no_redirect")))?;
                    form::save(&site, &ctx.form, Some(id), &tr(ui, "redirects.actions.saved")).await
                }
            },
            [Need::Row, Need::Form],
        );
        let body = s.form("redirectEdit", (form::fields(s, locales), footer(s, "redirectEditCancel", save)));
        s.action("redirectEdit")
            .label(tr(ui, "redirects.actions.edit"))
            .modal(tr(ui, "redirects.actions.edit_title"), Some(body.into_node()), None)
            .query(
                move |ctx: RowCtx<RowKey>| {
                    let site = load.clone();
                    async move { form::load(&site, ctx.row.map(|r| r.id), ui).await }
                },
                [Need::Row],
            )
            .hidden_if(Cond::not_empty("id"))
    }

    fn delete_action(&self, s: &S) -> ActionBuilder {
        let ui = ui_locale(s);
        let site = self.site.clone();
        s.action("redirectDelete")
            .label(tr(ui, "redirects.actions.delete"))
            .icon("trash")
            .color(Color::Danger)
            .confirm(tr(ui, "redirects.actions.delete_title"), Some(&*tr(ui, "redirects.actions.delete_confirm")))
            .on_row(move |ctx: RowCtx<RowKey>| {
                let site = site.clone();
                async move {
                    let id = ctx
                        .row
                        .map(|r| r.id)
                        .ok_or_else(|| AdminError::not_found(tr(ui, "redirects.rust.no_redirect")))?;
                    site.store.delete_redirect(id).await.map_err(AdminError::internal)?;
                    Ok(Effects::new().notify(tr(ui, "redirects.actions.deleted")).refresh_table(REDIRECTS_SOURCE))
                }
            })
    }
}

/// Cancel and the submit button, right-aligned.
fn footer(s: &S, cancel: &str, submit: ActionBuilder) -> Node {
    let ui = ui_locale(s);
    let cancel = s
        .action(cancel)
        .label(tr(ui, "common.actions.cancel"))
        .on_click(|_| async { Ok(Effects::new().close_modal()) });
    s.flex().justify(Justify::End).gap(2).schema((s.spacer(), cancel, submit)).into_node()
}
