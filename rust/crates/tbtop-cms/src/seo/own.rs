//! A page's own SEO text: the `seo` blob's per-locale overrides, else its columns.
//! A port of PHP `LocalizedSeo` + `PageOwnSeo` + `PageTranslation::firstText`.

use serde_json::Value;

use crate::locale::{Locales, is_blank};
use crate::store::PageRow;

/// A plain string, or the locale's entry of a locale map; `""` otherwise. No fallback.
pub(crate) fn localized(raw: Option<&Value>, locale: &str) -> String {
    match raw {
        Some(Value::String(s)) => s.clone(),
        Some(Value::Object(map)) => map.get(locale).and_then(Value::as_str).unwrap_or_default().to_string(),
        _ => String::new(),
    }
}

/// `seo.{key}` of the page.
pub(crate) fn seo_value<'a>(page: &'a PageRow, key: &str) -> Option<&'a Value> {
    page.seo.as_ref()?.get(key)
}

/// The first non-blank text of `columns`, trying every column in the locale, then every
/// column in the fallback.
pub(crate) fn first_text(page: &PageRow, columns: &[&str], locales: &Locales) -> String {
    for locale in [&locales.locale, &locales.fallback] {
        for column in columns {
            if let Some(Value::String(s)) = page.translations(column).get(locale.as_str())
                && !is_blank(&Value::String(s.clone()))
            {
                return s.clone();
            }
        }
    }
    String::new()
}

/// `seo.title`, else the title or name column.
pub(crate) fn title(page: &PageRow, locales: &Locales) -> String {
    non_empty(localized(seo_value(page, "title"), &locales.locale))
        .unwrap_or_else(|| first_text(page, &["title", "name"], locales))
}

/// What the page is called on itself: its heading, else its name.
pub(crate) fn label(page: &PageRow, locales: &Locales) -> String {
    first_text(page, &["heading", "name"], locales)
}

/// `seo.description`, else the summary.
pub(crate) fn description(page: &PageRow, locales: &Locales) -> String {
    non_empty(localized(seo_value(page, "description"), &locales.locale))
        .unwrap_or_else(|| first_text(page, &["summary"], locales))
}

pub(crate) fn non_empty(s: String) -> Option<String> {
    (!s.is_empty()).then_some(s)
}
