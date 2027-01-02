//! [`SubmitContext`]: where a submission came from, and [`SubmitContext::save`] into the inbox.

use std::sync::Mutex;

use serde::Serialize;
use serde_json::Value;

use super::SubmitError;
use crate::site::Site;
use crate::store::{LeadStatus, PageRow, SubmissionChange, SubmissionRow};

/// Where a submission came from, and the way into the inbox.
pub struct SubmitContext {
    pub locale: String,
    pub default_locale: String,
    pub page: PageRow,
    site: Site,
    block_id: String,
    kind: String,
    now: i64,
    mode: Mode,
    /// `Some` once [`save`](Self::save) ran: the row, or `None` when storing is off.
    saved: Mutex<Option<Option<i64>>>,
}

enum Mode {
    /// A visitor's submit: `save` writes a row.
    Submit,
    /// An admin's retry of a stored row: `save` hands back that row.
    Retry(i64),
    /// Only reading the form (its labels): `save` fails.
    Inspect,
}

/// The parts of a [`SubmitContext`] the cms fills in.
pub(super) struct Origin<'a> {
    pub(super) site: &'a Site,
    pub(super) page: PageRow,
    pub(super) locale: String,
    pub(super) default_locale: String,
    pub(super) block_id: &'a str,
    pub(super) kind: &'a str,
    pub(super) now: i64,
}

impl SubmitContext {
    fn new(origin: Origin<'_>, mode: Mode) -> Self {
        Self {
            locale: origin.locale,
            default_locale: origin.default_locale,
            page: origin.page,
            site: origin.site.clone(),
            block_id: origin.block_id.to_string(),
            kind: origin.kind.to_string(),
            now: origin.now,
            mode,
            saved: Mutex::new(None),
        }
    }

    pub(super) fn submit(origin: Origin<'_>) -> Self {
        Self::new(origin, Mode::Submit)
    }

    pub(super) fn retry(origin: Origin<'_>, id: i64) -> Self {
        Self::new(origin, Mode::Retry(id))
    }

    pub(super) fn inspect(origin: Origin<'_>) -> Self {
        Self::new(origin, Mode::Inspect)
    }

    /// The placed block's id on the page or in a layout.
    pub fn block_id(&self) -> &str {
        &self.block_id
    }

    /// The block's kind.
    pub fn kind(&self) -> &str {
        &self.kind
    }

    /// Stores the submission in the inbox (`tbtop_form_submissions`): what `input` serializes
    /// to, with the page, block, kind and locale. Call it first and reach outside (a CRM, a
    /// queue) after it: a later error then marks the row `Failed` and the visitor still sees
    /// success, so they do not send it twice. With `FormsConfig.store` off it stores nothing.
    /// A second call hands back the same submission.
    pub async fn save<T: Serialize + ?Sized>(&self, input: &T) -> Result<Submission, SubmitError> {
        if let Some(id) = *self.saved.lock().expect("saved lock") {
            return Ok(self.submission(id));
        }
        let id = match self.mode {
            Mode::Inspect => return Err(SubmitError::new("this context only reads the form")),
            Mode::Retry(id) => Some(id),
            Mode::Submit if !self.site.config.forms.store => None,
            Mode::Submit => Some(self.insert(input).await?),
        };
        *self.saved.lock().expect("saved lock") = Some(id);
        Ok(self.submission(id))
    }

    /// `Some` once [`save`](Self::save) ran (`Some(None)`: storing is off).
    pub(super) fn saved(&self) -> Option<Option<i64>> {
        *self.saved.lock().expect("saved lock")
    }

    async fn insert<T: Serialize + ?Sized>(&self, input: &T) -> Result<i64, SubmitError> {
        let Value::Object(payload) = serde_json::to_value(input).map_err(|e| SubmitError::new(e.to_string()))? else {
            return Err(SubmitError::new("a form's input must serialize to an object"));
        };
        let row = SubmissionRow {
            page_id: Some(self.page.id),
            block_id: self.block_id.clone(),
            kind: self.kind.clone(),
            locale: self.locale.clone(),
            payload,
            ..SubmissionRow::default()
        };
        self.site.store.insert_submission(&row, self.now).await.map_err(|e| SubmitError::new(e.to_string()))
    }

    fn submission(&self, id: Option<i64>) -> Submission {
        Submission { id, site: self.site.clone(), now: self.now }
    }
}

/// A submission [`SubmitContext::save`] stored.
pub struct Submission {
    id: Option<i64>,
    site: Site,
    now: i64,
}

impl Submission {
    /// The row's id; `None` when storing is off.
    pub fn id(&self) -> Option<i64> {
        self.id
    }

    /// Moves it in the manager's workflow (`New` → `Processed`, …). Does nothing when storing
    /// is off.
    pub async fn mark(&self, status: LeadStatus) -> Result<(), SubmitError> {
        let Some(id) = self.id else { return Ok(()) };
        let change = SubmissionChange { lead_status: Some(status), ..SubmissionChange::default() };
        self.site
            .store
            .update_submissions(&[id], &change, None, self.now)
            .await
            .map_err(|e| SubmitError::new(e.to_string()))?;
        Ok(())
    }
}
