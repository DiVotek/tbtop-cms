//! `/admin/cms/not-found`: the 404 log. Active and ignored tabs, a redirect made from a row
//! (which ignores it), ignore / unignore, delete, and the bulk forms of both. A port of PHP
//! `NotFoundLogPage` (no audit; "Create redirect" stays on a row that has one, and the
//! redirect's own uniqueness check answers).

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
        let locales = form::locale_options(&self.site).await?;
        let table = s
            .table(NOT_FOUND_SOURCE)
            .source(crate::admin::driver::source("tbtop_not_found_hits"))
            .driver(crate::admin::driver::sql())
            .columns([
                Column::new("path").label("Path").emphasized(),
                Column::new("locale").label("Locale"),
                Column::new("hits").label("Hits").sortable().align(ColumnAlign::Right),
                Column::new("last_seen_at").label("Last seen").datetime("Y-m-d H:i").sortable(),
                Column::new("last_referer").label("Last referer").toggleable().hidden_by_default().muted(),
                Column::new("last_user_agent").label("Last user agent").toggleable().hidden_by_default().muted(),
                Column::new("is_ignored").label("Ignored").boolean().toggleable().hidden_by_default(),
            ])
            .tabs([
                Tab::new("active").label("Active").count().where_eq("is_ignored", false),
                Tab::new("ignored").label("Ignored").count().where_eq("is_ignored", true),
            ])
            .searchable(["path"])
            .default_sort("last_seen_at", SortDir::Desc)
            .per_page(25)
            .empty_state(
                "No 404s recorded",
                Some("Paths visitors asked for that no page or redirect answers show up here."),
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
            s.display_text("Paths that answered 404: fix the link, add a redirect, or ignore them.")
                .variant(TextVariant::Muted),
            table,
        )))
    }
}

impl NotFoundLogPage {
    /// A redirect from the row's path; saving it ignores the row.
    fn redirect_action(&self, s: &S, locales: &[FieldOption]) -> ActionBuilder {
        let site = self.site.clone();
        let save = s.action("notFoundCreateRedirectSave").label("Create redirect").color(Color::Primary).handle(
            move |ctx: ActionCtx<serde_json::Map<String, Value>, HitRow>| {
                let site = site.clone();
                async move {
                    let row = ctx.row.ok_or_else(|| AdminError::not_found("No 404 row."))?;
                    let mut fields = ctx.form.clone();
                    fields.insert("from_path".into(), json!(row.path));
                    let now = laravel::now().timestamp().as_second();
                    match site.save_redirect(&form::input(&fields), None, now).await {
                        Ok(_) => {}
                        Err(RedirectError::Invalid { message, .. }) => return Ok(Effects::new().halt_modal(message)),
                        Err(RedirectError::Store(e)) => return Err(AdminError::internal(e)),
                    }
                    site.store.set_not_found_ignored(&[row.id], true).await.map_err(AdminError::internal)?;
                    Ok(Effects::new().notify("Redirect created").close_modal().refresh_table(NOT_FOUND_SOURCE))
                }
            },
            [Need::Row, Need::Form],
        );
        let cancel = s
            .action("notFoundCreateRedirectCancel")
            .label("Cancel")
            .on_click(|_| async { Ok(Effects::new().close_modal()) });
        let body = s.form(
            "notFoundCreateRedirect",
            (
                s.text("from_path").label("From path").disabled_if(Cond::not_empty("from_path")),
                s.select("locale").label("Locale").options(locales.to_vec()),
                s.text("to_path").label("Redirect to").required().helper_text("Local path or full external URL."),
                s.select("status_code").label("Status").required().options(form::statuses()),
                s.flex().justify(Justify::End).gap(2).schema((s.spacer(), cancel, save)),
            ),
        );
        s.action("notFoundCreateRedirect")
            .label("Create redirect")
            .icon("corner-up-right")
            .modal("Create redirect", Some(body.into_node()), None)
            .query(
                |ctx: RowCtx<HitRow>| async move {
                    let row = ctx.row.ok_or_else(|| AdminError::not_found("No 404 row."))?;
                    let locale = if row.locale.is_empty() { ALL_LOCALES.to_string() } else { row.locale };
                    Ok(json!({ "from_path": row.path, "locale": locale, "to_path": "", "status_code": "301" }))
                },
                [Need::Row],
            )
    }

    fn ignore_action(&self, s: &S, name: &str, ignore: bool) -> ActionBuilder {
        let site = self.site.clone();
        let (label, done) = if ignore { ("Ignore", "Ignored") } else { ("Unignore", "Back in the log") };
        let hidden = if ignore { Cond::truthy("is_ignored") } else { Cond::negate(Cond::truthy("is_ignored")) };
        s.action(name)
            .label(label)
            .on_row(move |ctx: RowCtx<RowKey>| {
                let site = site.clone();
                async move {
                    let id = ctx.row.map(|r| r.id).ok_or_else(|| AdminError::not_found("No 404 row."))?;
                    site.store.set_not_found_ignored(&[id], ignore).await.map_err(AdminError::internal)?;
                    Ok(Effects::new().notify(done).refresh_table(NOT_FOUND_SOURCE))
                }
            })
            .hidden_if(hidden)
    }

    fn delete_action(&self, s: &S) -> ActionBuilder {
        let site = self.site.clone();
        s.action("notFoundDelete")
            .label("Delete")
            .icon("trash")
            .color(Color::Danger)
            .confirm("Delete this row?", Some("It comes back on the next miss."))
            .on_row(move |ctx: RowCtx<RowKey>| {
                let site = site.clone();
                async move {
                    let id = ctx.row.map(|r| r.id).ok_or_else(|| AdminError::not_found("No 404 row."))?;
                    site.store.delete_not_found(&[id]).await.map_err(AdminError::internal)?;
                    Ok(Effects::new().notify("Deleted").refresh_table(NOT_FOUND_SOURCE))
                }
            })
    }

    fn bulk_ignore_action(&self, s: &S) -> ActionBuilder {
        let site = self.site.clone();
        s.action("notFoundBulkIgnore").label("Ignore").on_selection(move |ctx: SelectionCtx<Value>| {
            let site = site.clone();
            async move {
                site.store.set_not_found_ignored(&keys(&ctx.selection), true).await.map_err(AdminError::internal)?;
                Ok(Effects::new().notify("Ignored").refresh_table(NOT_FOUND_SOURCE))
            }
        })
    }

    fn bulk_delete_action(&self, s: &S) -> ActionBuilder {
        let site = self.site.clone();
        s.action("notFoundBulkDelete")
            .label("Delete")
            .color(Color::Danger)
            .confirm("Delete the selected rows?", Some("They come back on the next miss."))
            .on_selection(move |ctx: SelectionCtx<Value>| {
                let site = site.clone();
                async move {
                    let deleted =
                        site.store.delete_not_found(&keys(&ctx.selection)).await.map_err(AdminError::internal)?;
                    Ok(Effects::new().notify(format!("Deleted {deleted} row(s)")).refresh_table(NOT_FOUND_SOURCE))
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
