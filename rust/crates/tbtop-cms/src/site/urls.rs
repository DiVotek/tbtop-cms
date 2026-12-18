//! Site URLs. A port of PHP `PageUrl`.

use super::Site;
use crate::store::LanguageRow;

impl Site {
    /// `/uk/path` off the default locale, `/path` on it.
    pub(crate) fn url_path(&self, path: &str, locale: &str, default: &str) -> String {
        let path = path.trim_matches('/');
        if !locale.is_empty() && locale != default {
            return if path.is_empty() { format!("/{locale}") } else { format!("/{locale}/{path}") };
        }
        format!("/{path}")
    }

    pub(crate) fn absolute(&self, url_path: &str) -> String {
        if url_path == "/" { self.config.base_url() } else { format!("{}{url_path}", self.config.base_url()) }
    }

    pub(crate) fn markdown_url(&self, path: &str, locale: &str, default: &str) -> String {
        let path = if path.is_empty() { "index" } else { path };
        self.absolute(&format!("{}.md", self.url_path(path, locale, default)))
    }
}

/// `/uk/pro-nas` → (`uk`, `pro-nas`); a path without a known non-default prefix is the
/// default locale's.
pub(super) fn split_locale(uri: &str, languages: &[LanguageRow], default: &str) -> (String, String) {
    let path = uri.split('?').next().unwrap_or("").trim_matches('/');
    let (first, rest) = path.split_once('/').unwrap_or((path, ""));
    let prefixed = languages.iter().any(|l| l.is_frontend_active && l.locale == first && l.locale != default);
    if prefixed { (first.to_string(), rest.to_string()) } else { (default.to_string(), path.to_string()) }
}
