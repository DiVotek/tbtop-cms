//! Redirects for a path no page answers. A port of PHP `RedirectResolver`.

use super::answer::Answer;
use super::{Site, SiteError};
use crate::locale::Locales;
use crate::store::RedirectRow;

const MAX_HOPS: usize = 10;

impl Site {
    /// The redirect for `path`, following chains; `None` for no match or a loop.
    pub(super) async fn redirect(
        &self,
        path: &str,
        locales: &Locales,
        query: Option<&str>,
    ) -> Result<Option<Answer>, SiteError> {
        let from = normalize(path);
        let Some(first) = self.match_redirect(&from, &locales.locale).await? else { return Ok(None) };
        let Some(target) = self.follow(first.clone(), from, &locales.locale).await? else { return Ok(None) };
        let url = if is_external(&target) {
            target
        } else {
            self.absolute(&self.url_path(&target, &locales.locale, &locales.fallback))
        };
        Ok(Some(Answer::Redirect { location: with_query(url, query), status: first.status_code }))
    }

    /// The locale's own row wins over an any-locale one.
    async fn match_redirect(&self, from: &str, locale: &str) -> Result<Option<RedirectRow>, SiteError> {
        if let Some(row) = self.store.redirect(from, Some(locale)).await? {
            return Ok(Some(row));
        }
        Ok(self.store.redirect(from, None).await?)
    }

    async fn follow(&self, mut redirect: RedirectRow, from: String, locale: &str) -> Result<Option<String>, SiteError> {
        let mut seen = vec![from];
        for _ in 0..MAX_HOPS {
            if is_external(&redirect.to_path) {
                return Ok(Some(redirect.to_path));
            }
            let to = normalize(&redirect.to_path);
            if seen.contains(&to) {
                return Ok(None);
            }
            match self.match_redirect(&to, locale).await? {
                Some(next) => {
                    seen.push(to);
                    redirect = next;
                }
                None => return Ok(Some(to)),
            }
        }
        Ok(None)
    }
}

/// Browsers fold `\` into `/`, so `\\evil.example` is as external as `//evil.example`.
fn is_external(target: &str) -> bool {
    let target = target.replace('\\', "/");
    target.starts_with("http://") || target.starts_with("https://") || target.starts_with("//")
}

fn normalize(path: &str) -> String {
    path.trim_matches(['/', '\\']).to_string()
}

/// Carries the request's query over, before any fragment; a target with its own query keeps it.
fn with_query(url: String, query: Option<&str>) -> String {
    let Some(query) = query else { return url };
    if url.contains('?') {
        return url;
    }
    match url.split_once('#') {
        Some((base, fragment)) => format!("{base}?{query}#{fragment}"),
        None => format!("{url}?{query}"),
    }
}
