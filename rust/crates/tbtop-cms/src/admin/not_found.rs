//! `/admin/cms/not-found`: the 404 log. Active and ignored tabs, a redirect made from a row
//! (which ignores it), ignore / unignore, delete, and the bulk forms of both. A port of PHP
//! `NotFoundLogPage` (no audit; "Create redirect" stays on a row that has one, and the
//! redirect's own uniqueness check answers).

use crate::admin::{tr, ui_locale};
use serde::Deserialize;
use serde_json::{Value, json};
use tbtop_admin::prelude::*;

use super::redirects::form::{self, ALL_LOCALES};
use crate::redirects::RedirectError;
use crate::site::Site;

/// The table's source name.
pub const NOT_FOUND_SOURCE: &str = "cms_not_found";

pub struct NotFoundLogPage {
    pub(in crate::admin) site: Site,
}

#[derive(Deserialize)]
struct RowKey {
    id: i64,
}

/// The clicked row with what the redirect form starts from.
#[derive(Deserialize)]
struct HitRow {
    id: i64,
    #[serde(default)]
    path: String,
    #[serde(default)]
    locale: String,
}

#[async_trait]
impl Page for NotFoundLogPage {
    fn path(&self) -> &str {
        "cms/not-found"
    }

    fn title(&self) -> &str {
        "404 log"
    }

    fn nav_group(&self) -> Option<&str> {
        Some("Content")
    }

    fn icon(&self) -> Option<&str> {
        Some("file-question")
    }

    fn nav_sort(&self) -> i32 {
        25
    }

    async fn structure(&self, s: &S) -> Result<Node, AdminError> {
        let ui = ui_locale(s);
        let locales = form::locale_options(s, &self.site).await?;
        let table = s
            .table(NOT_FOUND_SOURCE)
            .source(crate::admin::driver::source("tbtop_not_found_hits"))
            .driver(crate::admin::driver::sql())
            .columns([
                Column::new("path").label(tr(ui, "not-found.columns.path")).emphasized(),
                Column::new("locale").label(tr(ui, "not-found.columns.locale")),
                Column::new("hits").label(tr(ui, "not-found.columns.hits")).sortable().align(ColumnAlign::Right),
                Column::new("last_seen_at")
                    .label(tr(ui, "not-found.columns.last_seen_at"))
                    .datetime("Y-m-d H:i")
                    .sortable(),
                Column::new("last_referer")
                    .label(tr(ui, "not-found.columns.last_referer"))
                    .toggleable()
                    .hidden_by_default()
                    .muted(),
                Column::new("last_user_agent")
                    .label(tr(ui, "not-found.columns.last_user_agent"))
                    .toggleable()
                    .hidden_by_default()
                    .muted(),
                Column::new("is_ignored")
                    .label(tr(ui, "not-found.columns.is_ignored"))
                    .boolean()
                    .toggleable()
                    .hidden_by_default(),
            ])
            .tabs([
                Tab::new("active").label(tr(ui, "not-found.tabs.active")).count().where_eq("is_ignored", false),
                Tab::new("ignored").label(tr(ui, "not-found.columns.is_ignored")).count().where_eq("is_ignored", true),
            ])
            .searchable(["path"])
            .default_sort("last_seen_at", SortDir::Desc)
            .per_page(25)
            .empty_state(
                tr(ui, "not-found.empty.title"),
                Some(&*tr(ui, "not-found.rust.paths_visitors_asked_for_that")),
                Some("file-question"),
            )
            .row_actions([
                self.redirect_action(s, &locales),
                self.ignore_action(s, "notFoundIgnore", true),
                self.ignore_action(s, "notFoundUnignore", false),
                self.delete_action(s),
            ])
            .bulk_actions([self.bulk_ignore_action(s), self.bulk_delete_action(s)]);
        Ok(s.stack((
            s.display_text(tr(ui, "not-found.rust.paths_that_answered_404_fix")).variant(TextVariant::Muted),
            table,
        )))
    }
}

impl NotFoundLogPage {
    /// A redirect from the row's path; saving it ignores the row.
    fn redirect_action(&self, s: &S, locales: &[FieldOption]) -> ActionBuilder {
        let ui = ui_locale(s);
        let site = self.site.clone();
        let save = s
            .action("notFoundCreateRedirectSave")
            .label(tr(ui, "not-found.actions.create_redirect"))
            .color(Color::Primary)
            .handle(
                move |ctx: ActionCtx<serde_json::Map<String, Value>, HitRow>| {
                    let site = site.clone();
                    async move {
                        let row = ctx.row.ok_or_else(|| AdminError::not_found(tr(ui, "not-found.rust.no_404_row")))?;
                        let mut fields = ctx.form.clone();
                        fields.insert("from_path".into(), json!(row.path));
                        let now = laravel::now().timestamp().as_second();
                        match site.save_redirect(&form::input(&fields), None, now).await {
                            Ok(_) => {}
                            Err(RedirectError::Invalid { message, .. }) => {
                                return Ok(Effects::new().halt_modal(message));
                            }
                            Err(RedirectError::Store(e)) => return Err(AdminError::internal(e)),
                        }
                        site.store.set_not_found_ignored(&[row.id], true).await.map_err(AdminError::internal)?;
                        Ok(Effects::new()
                            .notify(tr(ui, "redirects.actions.created"))
                            .close_modal()
                            .refresh_table(NOT_FOUND_SOURCE))
                    }
                },
                [Need::Row, Need::Form],
            );
        let cancel = s
            .action("notFoundCreateRedirectCancel")
            .label(tr(ui, "not-found.actions.cancel"))
            .on_click(|_| async { Ok(Effects::new().close_modal()) });
        let body = s.form(
            "notFoundCreateRedirect",
            (
                s.text("from_path")
                    .label(tr(ui, "redirects.fields.from_path"))
                    .disabled_if(Cond::not_empty("from_path")),
                s.select("locale").label(tr(ui, "not-found.columns.locale")).options(locales.to_vec()),
                s.text("to_path")
                    .label(tr(ui, "not-found.rust.redirect_to"))
                    .required()
                    .helper_text(tr(ui, "redirects.helpers.to_path")),
                s.select("status_code")
                    .label(tr(ui, "not-found.fields.status_code"))
                    .required()
                    .options(form::statuses(ui)),
                s.flex().justify(Justify::End).gap(2).schema((s.spacer(), cancel, save)),
            ),
        );
        s.action("notFoundCreateRedirect")
            .label(tr(ui, "not-found.actions.create_redirect"))
            .icon("corner-up-right")
            .modal(tr(ui, "not-found.actions.create_redirect"), Some(body.into_node()), None)
            .query(
                move |ctx: RowCtx<HitRow>| async move {
                    let row = ctx.row.ok_or_else(|| AdminError::not_found(tr(ui, "not-found.rust.no_404_row")))?;
                    let locale = if row.locale.is_empty() { ALL_LOCALES.to_string() } else { row.locale };
                    Ok(json!({ "from_path": row.path, "locale": locale, "to_path": "", "status_code": "301" }))
                },
                [Need::Row],
            )
    }

    fn ignore_action(&self, s: &S, name: &str, ignore: bool) -> ActionBuilder {
        let ui = ui_locale(s);
        let site = self.site.clone();
        let (label, done) = if ignore {
            (tr(ui, "not-found.actions.ignore"), tr(ui, "not-found.columns.is_ignored"))
        } else {
            (tr(ui, "not-found.actions.unignore"), tr(ui, "not-found.rust.back_in_the_log"))
        };
        let hidden = if ignore { Cond::truthy("is_ignored") } else { Cond::negate(Cond::truthy("is_ignored")) };
        s.action(name)
            .label(label)
            .on_row(move |ctx: RowCtx<RowKey>| {
                let (site, done) = (site.clone(), done.clone());
                async move {
                    let id = ctx
                        .row
                        .map(|r| r.id)
                        .ok_or_else(|| AdminError::not_found(tr(ui, "not-found.rust.no_404_row")))?;
                    site.store.set_not_found_ignored(&[id], ignore).await.map_err(AdminError::internal)?;
                    Ok(Effects::new().notify(done).refresh_table(NOT_FOUND_SOURCE))
                }
            })
            .hidden_if(hidden)
    }

    fn delete_action(&self, s: &S) -> ActionBuilder {
        let ui = ui_locale(s);
        let site = self.site.clone();
        s.action("notFoundDelete")
            .label(tr(ui, "not-found.actions.delete"))
            .icon("trash")
            .color(Color::Danger)
            .confirm(tr(ui, "not-found.actions.delete_title"), Some(&*tr(ui, "not-found.rust.it_comes_back_on_the")))
            .on_row(move |ctx: RowCtx<RowKey>| {
                let site = site.clone();
                async move {
                    let id = ctx
                        .row
                        .map(|r| r.id)
                        .ok_or_else(|| AdminError::not_found(tr(ui, "not-found.rust.no_404_row")))?;
                    site.store.delete_not_found(&[id]).await.map_err(AdminError::internal)?;
                    Ok(Effects::new().notify(tr(ui, "not-found.actions.deleted")).refresh_table(NOT_FOUND_SOURCE))
                }
            })
    }

    fn bulk_ignore_action(&self, s: &S) -> ActionBuilder {
        let ui = ui_locale(s);
        let site = self.site.clone();
        s.action("notFoundBulkIgnore").label(tr(ui, "not-found.actions.ignore")).on_selection(
            move |ctx: SelectionCtx<Value>| {
                let site = site.clone();
                async move {
                    site.store
                        .set_not_found_ignored(&keys(&ctx.selection), true)
                        .await
                        .map_err(AdminError::internal)?;
                    Ok(Effects::new().notify(tr(ui, "not-found.columns.is_ignored")).refresh_table(NOT_FOUND_SOURCE))
                }
            },
        )
    }

    fn bulk_delete_action(&self, s: &S) -> ActionBuilder {
        let ui = ui_locale(s);
        let site = self.site.clone();
        s.action("notFoundBulkDelete")
            .label(tr(ui, "not-found.actions.delete"))
            .color(Color::Danger)
            .confirm(
                tr(ui, "not-found.rust.delete_the_selected_rows"),
                Some(&*tr(ui, "not-found.rust.they_come_back_on_the")),
            )
            .on_selection(move |ctx: SelectionCtx<Value>| {
                let site = site.clone();
                async move {
                    let deleted =
                        site.store.delete_not_found(&keys(&ctx.selection)).await.map_err(AdminError::internal)?;
                    Ok(Effects::new()
                        .notify(crate::lang::choice(
                            ui,
                            "not-found.rust.deleted_count",
                            i64::try_from(deleted).unwrap_or(i64::MAX),
                            &[],
                        ))
                        .refresh_table(NOT_FOUND_SOURCE))
                }
            })
    }
}

/// Selected row keys as ids (the client may send them as text).
fn keys(selection: &[Value]) -> Vec<i64> {
    selection
        .iter()
        .filter_map(|key| match key {
            Value::Number(n) => n.as_i64(),
            Value::String(text) => text.parse().ok(),
            _ => None,
        })
        .collect()
}
