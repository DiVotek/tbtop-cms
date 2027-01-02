//! The checks a redirect save runs, in PHP's order: paths present, `from` local, `to` a
//! local path or an allow-listed http(s) URL, status 301/302, `from` unused in its
//! locale and not a page's path, no loop through the other redirects.

use super::path::{is_external, normalize, scheme_and_host};
use crate::site::Site;
use crate::store::{RedirectRow, StoreError};

const MAX_HOPS: usize = 20;

/// What the editor submitted. `locale` None applies to every locale.
#[derive(Clone, Debug, Default)]
pub struct RedirectInput {
    pub locale: Option<String>,
    pub from: String,
    pub to: String,
    pub status: u16,
}

/// A rejected save: the form field at fault and the message for the editor.
#[derive(Debug, thiserror::Error)]
pub enum RedirectError {
    #[error("{message}")]
    Invalid { field: &'static str, message: &'static str },
    #[error(transparent)]
    Store(#[from] StoreError),
}

fn invalid(field: &'static str, message: &'static str) -> RedirectError {
    RedirectError::Invalid { field, message }
}

impl Site {
    /// The row `input` would store, or why it may not.
    pub(super) async fn check_redirect(
        &self,
        input: &RedirectInput,
        id: Option<i64>,
    ) -> Result<RedirectRow, RedirectError> {
        let from = normalize(&input.from);
        let raw_to = input.to.trim();
        if from.is_empty() || raw_to.is_empty() {
            return Err(invalid("from_path", "From and to paths are required."));
        }
        if is_external(&from) {
            return Err(invalid("from_path", "From path must be a local path, not an external URL."));
        }
        let to = if is_external(raw_to) { raw_to.to_string() } else { normalize(raw_to) };
        self.check_target(&to)?;
        if ![301, 302].contains(&input.status) {
            return Err(invalid("status_code", "Status code must be 301 or 302."));
        }
        let locale = input.locale.clone().filter(|l| !l.is_empty());
        let row =
            RedirectRow { locale, from_path: from, to_path: to, status_code: input.status, ..RedirectRow::default() };
        self.check_unique(&row, id).await?;
        self.check_not_shadowing(&row).await?;
        self.check_acyclic(&row, id).await?;
        Ok(row)
    }

    fn check_target(&self, to: &str) -> Result<(), RedirectError> {
        if !is_external(to) {
            return Ok(());
        }
        let url = to.replace('\\', "/");
        let (scheme, host) = scheme_and_host(&url);
        let (Some("http" | "https"), Some(host)) = (scheme, host) else {
            return Err(invalid("to_path", "External redirect target must be a valid http(s) URL with a host."));
        };
        if !self.config.allowed_external_hosts.iter().any(|h| h.eq_ignore_ascii_case(&host)) {
            return Err(invalid("to_path", "External redirect host is not allowlisted."));
        }
        Ok(())
    }

    async fn check_unique(&self, row: &RedirectRow, id: Option<i64>) -> Result<(), RedirectError> {
        let taken = self.other_redirects(&row.from_path, id).await?.iter().any(|r| r.locale == row.locale);
        if taken {
            return Err(invalid("from_path", "A redirect already exists for this path and locale."));
        }
        Ok(())
    }

    /// A redirect never fires on a path a page answers, so it may not be saved there.
    async fn check_not_shadowing(&self, row: &RedirectRow) -> Result<(), RedirectError> {
        let locales = match &row.locale {
            Some(locale) => vec![locale.clone()],
            None => self.store.languages().await?.into_iter().map(|l| l.locale).collect(),
        };
        for locale in locales {
            if self.store.page_id_by_path(&locale, &row.from_path).await?.is_some() {
                return Err(invalid("from_path", "A page already exists at this path."));
            }
        }
        Ok(())
    }

    /// Follows `to` through the stored redirects (the edited row left out) in every
    /// locale the new row applies to.
    async fn check_acyclic(&self, row: &RedirectRow, id: Option<i64>) -> Result<(), RedirectError> {
        if is_external(&row.to_path) {
            return Ok(());
        }
        let locales: Vec<Option<String>> = match &row.locale {
            Some(locale) => vec![Some(locale.clone())],
            None => {
                std::iter::once(None).chain(self.store.languages().await?.into_iter().map(|l| Some(l.locale))).collect()
            }
        };
        for locale in locales {
            self.check_chain(&row.from_path, &row.to_path, locale.as_deref(), id).await?;
        }
        Ok(())
    }

    async fn check_chain(
        &self,
        from: &str,
        to: &str,
        locale: Option<&str>,
        id: Option<i64>,
    ) -> Result<(), RedirectError> {
        let mut seen = vec![from.to_string()];
        let mut current = normalize(to);
        for _ in 0..MAX_HOPS {
            if seen.contains(&current) {
                return Err(invalid("to_path", "This redirect would create a loop."));
            }
            let others = self.other_redirects(&current, id).await?;
            let next = others
                .iter()
                .find(|r| r.locale.as_deref() == locale)
                .or_else(|| others.iter().find(|r| r.locale.is_none()))
                .filter(|r| !is_external(&r.to_path));
            let Some(next) = next else { return Ok(()) };
            seen.push(current);
            current = normalize(&next.to_path);
        }
        Err(invalid("to_path", "Redirect chain is too long."))
    }

    async fn other_redirects(&self, from: &str, id: Option<i64>) -> Result<Vec<RedirectRow>, StoreError> {
        let mut rows = self.store.redirects_from(from).await?;
        rows.retain(|r| Some(r.id) != id);
        Ok(rows)
    }
}
