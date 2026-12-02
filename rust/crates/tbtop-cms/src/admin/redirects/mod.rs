//! `/admin/cms/redirects`: the redirects table, a create modal, an edit modal on row click
//! and delete. A port of PHP `RedirectsPage` (no "updated by" column: no users yet).

pub(in crate::admin) mod form;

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
        let locales = form::locale_options(&self.site).await?;
        let table = s
            .table(REDIRECTS_SOURCE)
            .source(crate::admin::driver::source("tbtop_redirects"))
            .driver(crate::admin::driver::sql())
            .columns([
                Column::new("from_path").label("From").individually_searchable(),
                // PHP's formatters: `/` for the home page, "All locales", "301 Permanent".
                Column::new("to_path").label("To").individually_searchable().format_using(|v, _| match v.as_str() {
                    Some("") => Value::from("/"),
                    _ => v.clone(),
                }),
                Column::new("locale").label("Locale").format_using(|v, _| match v.as_str() {
                    None | Some("") => Value::from("All locales"),
                    _ => v.clone(),
                }),
                Column::new("status_code").label("Status").format_using(|v, _| match v.as_i64() {
                    Some(301) => Value::from("301 Permanent"),
                    Some(302) => Value::from("302 Temporary"),
                    _ => v.clone(),
                }),
                Column::new("is_auto").label("Auto").kind("boolean"),
            ])
            .searchable(["from_path", "to_path"])
            .default_sort("from_path", SortDir::Asc)
            .empty_state("No redirects yet", Some("Create your first redirect."), Some("arrow-right"))
            .header_actions([self.create_action(s, &locales)])
            .row_click("redirectEdit")
            .row_actions([self.edit_action(s, &locales), self.delete_action(s)]);
        Ok(s.stack((
            s.display_text("Redirects from old URLs to new ones, created on slug changes or added by hand.")
                .variant(TextVariant::Muted),
            table,
        )))
    }
}

impl RedirectsPage {
    fn create_action(&self, s: &S, locales: &[FieldOption]) -> ActionBuilder {
        let site = self.site.clone();
        let create =
            s.action("redirectCreateSave").label("Create").color(Color::Primary).on_form(move |ctx: ActionCtx| {
                let site = site.clone();
                async move { form::save(&site, &ctx.form, None, "Redirect created").await }
            });
        let body = s.form("redirectCreate", (form::fields(s, locales), footer(s, "redirectCreateCancel", create)));
        s.action("redirectCreate").label("New").icon("plus").color(Color::Primary).modal(
            "New redirect",
            Some(body.into_node()),
            None,
        )
    }

    /// Opened by a row click; no button of its own, as in PHP.
    fn edit_action(&self, s: &S, locales: &[FieldOption]) -> ActionBuilder {
        let (load, store) = (self.site.clone(), self.site.clone());
        let save = s.action("redirectEditSave").label("Save").color(Color::Primary).handle(
            move |ctx: ActionCtx<serde_json::Map<String, serde_json::Value>, RowKey>| {
                let site = store.clone();
                async move {
                    let id = ctx.row.map(|r| r.id).ok_or_else(|| AdminError::not_found("No redirect."))?;
                    form::save(&site, &ctx.form, Some(id), "Redirect saved").await
                }
            },
            [Need::Row, Need::Form],
        );
        let body = s.form("redirectEdit", (form::fields(s, locales), footer(s, "redirectEditCancel", save)));
        s.action("redirectEdit")
            .label("Edit")
            .modal("Edit redirect", Some(body.into_node()), None)
            .query(
                move |ctx: RowCtx<RowKey>| {
                    let site = load.clone();
                    async move { form::load(&site, ctx.row.map(|r| r.id)).await }
                },
                [Need::Row],
            )
            .hidden_if(Cond::not_empty("id"))
    }

    fn delete_action(&self, s: &S) -> ActionBuilder {
        let site = self.site.clone();
        s.action("redirectDelete")
            .label("Delete")
            .icon("trash")
            .color(Color::Danger)
            .confirm("Delete redirect?", Some("This cannot be undone."))
            .on_row(move |ctx: RowCtx<RowKey>| {
                let site = site.clone();
                async move {
                    let id = ctx.row.map(|r| r.id).ok_or_else(|| AdminError::not_found("No redirect."))?;
                    site.store.delete_redirect(id).await.map_err(AdminError::internal)?;
                    Ok(Effects::new().notify("Redirect deleted").refresh_table(REDIRECTS_SOURCE))
                }
            })
    }
}

/// Cancel and the submit button, right-aligned.
fn footer(s: &S, cancel: &str, submit: ActionBuilder) -> Node {
    let cancel = s.action(cancel).label("Cancel").on_click(|_| async { Ok(Effects::new().close_modal()) });
    s.flex().justify(Justify::End).gap(2).schema((s.spacer(), cancel, submit)).into_node()
}
