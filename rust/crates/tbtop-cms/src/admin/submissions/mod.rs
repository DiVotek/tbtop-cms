//! `/admin/cms/submissions`: the inbox of form submissions, and a page per submission.
//! A port of PHP `FormSubmissionsPage` and `FormSubmissionPage` without the retry (it comes
//! with the notifications), comments and the audit log.

mod detail;

use crate::admin::{tr, tr_with, ui_locale};
use std::sync::Arc;

use serde::Deserialize;
use serde_json::Value;
use tbtop_admin::prelude::*;

use crate::admin::driver::SubmissionsDriver;
use crate::site::Site;
use crate::store::{LeadStatus, SubmissionChange};
use crate::submissions::lead_label;

pub use detail::SubmissionPage;

/// The inbox table's source name.
pub const SUBMISSIONS_SOURCE: &str = "cms_submissions";

pub struct SubmissionsPage {
    pub(in crate::admin) site: Site,
}

/// The clicked row's key.
#[derive(Deserialize)]
struct RowKey {
    id: i64,
}

#[async_trait]
impl Page for SubmissionsPage {
    fn path(&self) -> &str {
        "cms/submissions"
    }

    fn title(&self) -> &str {
        "Form submissions"
    }

    fn nav_group(&self) -> Option<&str> {
        Some("Content")
    }

    fn icon(&self) -> Option<&str> {
        Some("inbox")
    }

    fn nav_sort(&self) -> i32 {
        30
    }

    async fn structure(&self, s: &S) -> Result<Node, AdminError> {
        let ui = ui_locale(s);
        let detail = SubmissionPage::url(&s.ctx, &[("submission", &"__id__")])?;
        let mut tabs = vec![Tab::new("all").label(tr(ui, "form-submissions.tabs.all"))];
        tabs.extend(LeadStatus::ALL.iter().map(|&status| {
            Tab::new(status.as_str()).label(lead_status_label(ui, status)).where_eq("lead_status", status.as_str())
        }));
        let table = s
            .table(SUBMISSIONS_SOURCE)
            .source(crate::admin::driver::source("tbtop_form_submissions"))
            .driver(Arc::new(SubmissionsDriver::new(&self.site, "en")))
            .columns([
                Column::new("payload").label(tr(ui, "form-submissions.columns.lead")).emphasized().format_using(
                    |payload, _| {
                        let payload = match payload {
                            Value::String(raw) => serde_json::from_str(raw).unwrap_or(Value::Null),
                            other => other.clone(),
                        };
                        Value::from(
                            payload
                                .as_object()
                                .and_then(lead_label)
                                .unwrap_or_else(|| tr(ui, "form-submissions.rust.unknown_lead")),
                        )
                    },
                ),
                Column::new("kind").label(tr(ui, "form-submissions.columns.form")),
                Column::new("page").label(tr(ui, "form-submissions.columns.page")).uses(["page_id"]),
                Column::new("lead_status").label(tr(ui, "form-submissions.columns.status")).badge(lead_badges(ui)),
                Column::new("created_at")
                    .label(tr(ui, "form-submissions.columns.submitted"))
                    .datetime("Y-m-d H:i")
                    .muted(),
            ])
            .tabs(tabs)
            .default_sort("created_at", SortDir::Desc)
            .empty_state(
                tr(ui, "form-submissions.empty.title"),
                Some(&*tr(ui, "form-submissions.empty.description")),
                Some("inbox"),
            )
            .record_url(move |row| {
                let id = row.get("id").map(|id| id.to_string()).unwrap_or_default();
                Value::from(detail.replace("__id__", &id))
            })
            .row_actions([self.delete_action(s)])
            .bulk_actions([
                self.lead_bulk_action(
                    s,
                    "markProcessedSelected",
                    &tr(ui, "form-submissions.actions.mark_processed"),
                    LeadStatus::Processed,
                ),
                self.lead_bulk_action(
                    s,
                    "discardSelected",
                    &tr(ui, "form-submissions.actions.discard"),
                    LeadStatus::Discarded,
                ),
                self.delete_bulk_action(s),
            ]);
        Ok(s.stack((
            s.display_text(tr(ui, "form-submissions.rust.everything_visitors_sent_through_the"))
                .variant(TextVariant::Muted),
            table,
        )))
    }
}

impl SubmissionsPage {
    fn delete_action(&self, s: &S) -> ActionBuilder {
        let ui = ui_locale(s);
        let site = self.site.clone();
        s.action("deleteSubmission")
            .label(tr(ui, "form-submissions.actions.delete"))
            .icon("trash")
            .color(Color::Danger)
            .confirm(
                tr(ui, "form-submissions.actions.delete_title"),
                Some(&*tr(ui, "form-submissions.actions.delete_confirm")),
            )
            .on_row(move |ctx: RowCtx<RowKey>| {
                let site = site.clone();
                async move {
                    let id = ctx
                        .row
                        .map(|r| r.id)
                        .ok_or_else(|| AdminError::not_found(tr(ui, "form-submissions.rust.no_submission")))?;
                    site.store.delete_submissions(&[id]).await.map_err(AdminError::internal)?;
                    Ok(Effects::new()
                        .notify(tr(ui, "form-submissions.actions.deleted"))
                        .refresh_table(SUBMISSIONS_SOURCE))
                }
            })
    }

    fn lead_bulk_action(&self, s: &S, name: &str, label: &str, status: LeadStatus) -> ActionBuilder {
        let ui = ui_locale(s);
        let site = self.site.clone();
        let (confirm, message) = match status {
            LeadStatus::Discarded => ("discard_bulk_title", "discard_bulk_confirm"),
            _ => ("mark_processed_bulk_title", "mark_processed_bulk_confirm"),
        };
        let (confirm, description) = (
            tr(ui, &format!("form-submissions.actions.{confirm}")),
            tr(ui, &format!("form-submissions.actions.{message}")),
        );
        let done = tr_with(
            ui,
            "form-submissions.status_section.updated",
            &[("status", &lead_status_label(ui, status).to_lowercase())],
        );
        s.action(name).label(label).confirm(confirm, Some(&description)).on_selection(
            move |ctx: SelectionCtx<Value>| {
                let (site, message) = (site.clone(), done.clone());
                async move {
                    let change = SubmissionChange { lead_status: Some(status), ..SubmissionChange::default() };
                    let now = laravel::now().timestamp().as_second();
                    site.store
                        .update_submissions(&keys(&ctx.selection), &change, None, now)
                        .await
                        .map_err(AdminError::internal)?;
                    Ok(Effects::new().notify(message).refresh_table(SUBMISSIONS_SOURCE))
                }
            },
        )
    }

    fn delete_bulk_action(&self, s: &S) -> ActionBuilder {
        let ui = ui_locale(s);
        let site = self.site.clone();
        s.action("deleteSelected")
            .label(tr(ui, "form-submissions.actions.delete"))
            .color(Color::Danger)
            .confirm(
                tr(ui, "form-submissions.actions.delete_bulk_title"),
                Some(&*tr(ui, "form-submissions.actions.delete_confirm")),
            )
            .on_selection(move |ctx: SelectionCtx<Value>| {
                let site = site.clone();
                async move {
                    let deleted =
                        site.store.delete_submissions(&keys(&ctx.selection)).await.map_err(AdminError::internal)?;
                    Ok(Effects::new()
                        .notify(crate::lang::choice(
                            ui,
                            "form-submissions.rust.deleted_count",
                            i64::try_from(deleted).unwrap_or(i64::MAX),
                            &[],
                        ))
                        .refresh_table(SUBMISSIONS_SOURCE))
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

pub(super) fn lead_status_label(ui: &str, status: LeadStatus) -> String {
    match status {
        LeadStatus::New => tr(ui, "form-submissions.statuses.new"),
        LeadStatus::Read => tr(ui, "form-submissions.statuses.read"),
        LeadStatus::Processed => tr(ui, "form-submissions.statuses.processed"),
        LeadStatus::Discarded => tr(ui, "form-submissions.statuses.discarded"),
    }
}

fn lead_badges(ui: &str) -> Vec<(&'static str, BadgeSpec)> {
    LeadStatus::ALL
        .iter()
        .map(|&status| {
            let color = match status {
                LeadStatus::New => Color::Danger,
                LeadStatus::Read => Color::Info,
                LeadStatus::Processed => Color::Success,
                LeadStatus::Discarded => Color::Gray,
            };
            (status.as_str(), BadgeSpec::new(lead_status_label(ui, status), color))
        })
        .collect()
}
