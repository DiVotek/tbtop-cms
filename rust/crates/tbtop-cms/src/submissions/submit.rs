//! `POST /_cms/forms/{locale}/{page}/{block}`: find the form, check it, store it, hand it to
//! the block. A port of PHP `FormSubmitController` and `FormBlockLocator`.

use std::sync::Arc;

use laravel::http::Request;
use laravel::validation::InvalidInput;
use serde_json::{Map, Value};
use tbtop_admin::dsl::S;

use super::context::Origin;
use super::{Rejection, SubmitContext};
use crate::blocks::{AnyBlock, Input};
use crate::forms::translatable_paths;
use crate::locale::Locales;
use crate::site::{Site, SiteError};
use crate::store::{PageRow, SubmissionChange, SubmissionRow, SubmissionStatus, shared_ref};

/// Which form a submit is for: the route's segments.
#[derive(Clone, Debug, Default)]
pub struct SubmitTarget {
    pub locale: String,
    /// The page's id, as the URL has it.
    pub page: String,
    /// The placed block's id.
    pub block: String,
}

/// What the route answers.
#[derive(Debug)]
pub enum SubmitAnswer {
    /// 404: no live page of that id, or no active form block of that id on it or in a layout.
    NotFound,
    /// Back to the form, as a success: the submission is saved (`None` when storing is off,
    /// the block keeps it elsewhere, or a bot tripped the honeypot). The row may be `Failed`
    /// when the block's handler failed after saving it.
    Accepted { submission: Option<i64> },
    /// Back to the form with the field errors (a JSON request gets them as a 422).
    Invalid(InvalidInput),
    /// The Request's `authorize` refused: 403.
    Forbidden,
    /// The block's handler failed before anything was saved: back to the form with
    /// `message` under `form`.
    Failed { message: String },
}

/// A form block found for a submit.
pub(super) struct Located {
    pub(super) kind: String,
    pub(super) block: Arc<dyn AnyBlock>,
    pub(super) data: Input,
}

impl Site {
    /// Answers a submit at `now` (Unix seconds). `request` is the HTTP request with its input
    /// loaded (a route handler's `Request` is). The team's notifications are not sent here: run
    /// [`Site::deliver_submission`] after the response, as PHP does on terminate.
    pub async fn submit(&self, request: &Request, submit: &SubmitTarget, now: i64) -> Result<SubmitAnswer, SiteError> {
        let languages = self.store.languages().await?;
        let default = languages.iter().find(|l| l.is_default).map(|l| l.locale.clone()).unwrap_or_default();
        let active = languages.iter().any(|l| l.is_frontend_active && l.locale == submit.locale);
        let locale = if active { submit.locale.clone() } else { default.clone() };
        let locales = Locales { locale, fallback: default, all: languages.iter().map(|l| l.locale.clone()).collect() };

        let page = match submit.page.parse::<i64>() {
            Ok(id) => self.store.page(id).await?.filter(|p| p.is_live(now)),
            Err(_) => None,
        };
        let Some(page) = page else { return Ok(SubmitAnswer::NotFound) };
        let Some(located) = self.locate(&page, &submit.block, &locales).await? else {
            return Ok(SubmitAnswer::NotFound);
        };
        let input: Map<String, Value> = request.parse().map_err(|e| SiteError::Submit(e.to_string()))?;
        if self.tripped_honeypot(&input) {
            // Looks exactly like success, so a bot learns nothing; nothing is kept.
            tracing::debug!(page = page.id, block = %submit.block, "form.submit.honeypot_tripped");
            return Ok(SubmitAnswer::Accepted { submission: None });
        }
        let form = located.block.as_form().expect("located blocks are forms");
        let ctx = SubmitContext::submit(self.origin(page, &locales, &submit.block, &located.kind, now));
        let taken = form.take(request, &input, &located.data, &ctx).await;
        self.settle(&ctx, taken, now).await
    }

    /// The answer, and the stored row's state, after the block's `handle`: a saved submission
    /// is the visitor's success even when `handle` failed after the save.
    async fn settle(
        &self,
        ctx: &SubmitContext,
        taken: Result<(), Rejection>,
        now: i64,
    ) -> Result<SubmitAnswer, SiteError> {
        let error = match taken {
            Ok(()) => None,
            Err(Rejection::Forbidden) => return Ok(SubmitAnswer::Forbidden),
            Err(Rejection::Invalid(errors)) => return Ok(SubmitAnswer::Invalid(errors)),
            Err(Rejection::Failed(e)) => return Err(SiteError::Submit(e)),
            Err(Rejection::Handler(e)) => Some(e.to_string()),
        };
        // Only a stored row makes a failure the visitor's success: with nothing kept (no `save`,
        // or storing off) they see the error and can send it again.
        let Some(Some(id)) = ctx.saved() else {
            let Some(error) = error else { return Ok(SubmitAnswer::Accepted { submission: None }) };
            tracing::error!(page = ctx.page.id, block = ctx.block_id(), %error, "form.submit.failed");
            return Ok(SubmitAnswer::Failed { message: submit_failed(&ctx.locale).to_string() });
        };
        let change = match &error {
            None => SubmissionChange { handled: true, ..SubmissionChange::default() },
            Some(error) => {
                tracing::error!(page = ctx.page.id, block = ctx.block_id(), %error, "form.submit.failed_after_save");
                SubmissionChange {
                    status: Some(SubmissionStatus::Failed),
                    error: Some(Some(error.clone())),
                    ..SubmissionChange::default()
                }
            }
        };
        self.store.update_submissions(&[id], &change, None, now).await?;
        Ok(SubmitAnswer::Accepted { submission: Some(id) })
    }

    /// The parts of a [`SubmitContext`] for a form block on `page`.
    pub(super) fn origin<'a>(
        &'a self,
        page: PageRow,
        locales: &Locales,
        block_id: &'a str,
        kind: &'a str,
        now: i64,
    ) -> Origin<'a> {
        Origin {
            site: self,
            page,
            locale: locales.locale.clone(),
            default_locale: locales.fallback.clone(),
            block_id,
            kind,
            now,
        }
    }

    /// The submitted fields' labels in `locale` from the block that took the submission;
    /// empty when the page or the block is gone.
    pub async fn submission_labels(
        &self,
        row: &SubmissionRow,
        locale: &str,
    ) -> Result<Vec<(String, String)>, SiteError> {
        let Some(page) = (match row.page_id {
            Some(id) => self.store.page(id).await?,
            None => None,
        }) else {
            return Ok(Vec::new());
        };
        let locales = self.locales_for(locale).await?;
        let Some(located) = self.locate(&page, &row.block_id, &locales).await? else { return Ok(Vec::new()) };
        let form = located.block.as_form().expect("located blocks are forms");
        // Reading the form only: nothing is written, so the time does not matter.
        let ctx = SubmitContext::inspect(self.origin(page, &locales, &row.block_id, &located.kind, 0));
        Ok(form.labels(&located.data, &ctx).await)
    }

    /// `locale` with the site's default as its fallback.
    pub(super) async fn locales_for(&self, locale: &str) -> Result<Locales, SiteError> {
        let languages = self.store.languages().await?;
        let default = languages.iter().find(|l| l.is_default).map(|l| l.locale.clone()).unwrap_or_default();
        let all = languages.iter().map(|l| l.locale.clone()).collect();
        Ok(Locales { locale: locale.to_string(), fallback: default, all })
    }

    /// The page's own blocks first, then the layouts' blocks areas; a shared row reads its
    /// shared block's data; inactive rows and blocks that are not forms do not count.
    pub(super) async fn locate(
        &self,
        page: &PageRow,
        block_id: &str,
        locales: &Locales,
    ) -> Result<Option<Located>, SiteError> {
        let mut raw = page.content.as_ref().and_then(|c| find_block(c, block_id)).cloned();
        if raw.is_none() {
            let layouts = self.store.layouts().await?;
            raw = layouts.iter().filter_map(|l| l.content.as_ref()).find_map(|c| find_block(c, block_id)).cloned();
        }
        let Some(raw) = raw else { return Ok(None) };
        let kind = raw.get("kind").and_then(Value::as_str).unwrap_or_default().to_string();
        let Some(block) = self.registries.blocks.get(&kind).filter(|b| b.as_form().is_some()) else {
            return Ok(None);
        };
        // A form placed by reference is configured on the shared block, not on the row.
        let data = match shared_ref(&raw) {
            Some(shared) => match self.store.shared_block(shared).await?.filter(|b| b.kind == kind) {
                Some(shared) => shared.data,
                None => return Ok(None),
            },
            None => raw.get("data").and_then(Value::as_object).cloned().unwrap_or_default(),
        };
        let paths = translatable_paths(&block.form(&S::new()));
        Ok(Some(Located { kind, data: Input::new(locales.flatten(&data, Some(&paths))), block }))
    }

    fn tripped_honeypot(&self, input: &Map<String, Value>) -> bool {
        let Some(field) = self.config.forms.honeypot_field.as_deref().filter(|f| !f.is_empty()) else {
            return false;
        };
        match input.get(field) {
            Some(Value::String(text)) => !text.trim().is_empty(),
            Some(Value::Null) | None => false,
            Some(_) => true,
        }
    }
}

/// The active row of `id` in a block list.
fn find_block<'a>(content: &'a Value, id: &str) -> Option<&'a Value> {
    content
        .as_array()?
        .iter()
        .find(|raw| raw.get("id").and_then(Value::as_str) == Some(id) && raw.get("active") != Some(&Value::Bool(false)))
}

/// `tbtop-cms::forms.submit_failed`.
fn submit_failed(locale: &str) -> &'static str {
    match locale {
        "uk" => "Вибачте, не вдалося обробити вашу заявку. Спробуйте ще раз.",
        _ => "Sorry, we could not process your submission. Please try again.",
    }
}
