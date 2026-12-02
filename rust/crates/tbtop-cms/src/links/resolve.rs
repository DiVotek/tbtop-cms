//! A stored link → `{href, type, label}` for the site. A port of PHP `LinkResolver`.

use serde_json::{Value, json};

use super::{LinkType, LinkValue};
use crate::blocks::ResolveContext;
use crate::store::PageRow;

impl ResolveContext {
    /// The link's `{href, type, label}`; null when it is malformed, its page is not live or
    /// has no path in this locale, or it has nothing to show as text.
    pub async fn link(&self, value: &Value) -> Value {
        let Some(link) = LinkValue::parse(value).filter(LinkValue::is_well_formed) else { return Value::Null };
        let (href, page) = match link.kind {
            LinkType::Page => match self.page_link(&link).await {
                Some((href, page)) => (href, Some(page)),
                None => return Value::Null,
            },
            LinkType::External => (link.value.clone().unwrap_or_default(), None),
            LinkType::Email => (format!("mailto:{}", link.value.as_deref().unwrap_or_default()), None),
            LinkType::Phone => (format!("tel:{}", link.tel_number()), None),
        };
        match self.link_label(&link, page.as_ref()) {
            Some(label) => json!({ "href": href, "type": link.kind.as_str(), "label": label }),
            None => Value::Null,
        }
    }

    async fn page_link(&self, link: &LinkValue) -> Option<(String, PageRow)> {
        let id = link.page_id()?;
        let (page, url) = futures::join!(self.page(id), self.page_url(id));
        let href = match &link.anchor {
            Some(anchor) => format!("{}#{anchor}", url?),
            None => url?,
        };
        Some((href, page?))
    }

    /// Authored text wins; otherwise the page's own name, or the target the author typed.
    fn link_label(&self, link: &LinkValue, page: Option<&PageRow>) -> Option<String> {
        let (locale, fallback) = (&self.locales.locale, &self.locales.fallback);
        link.label(locale, fallback)
            .or_else(|| page.and_then(|p| page_name(p, locale, fallback)))
            .or(link.value.clone())
    }
}

/// The page name in the locale, the fallback, else the first non-blank one.
fn page_name(page: &PageRow, locale: &str, fallback: &str) -> Option<String> {
    let names = page.translations("name");
    let filled = |v: &Value| v.as_str().filter(|s| !s.trim().is_empty()).map(str::to_string);
    [locale, fallback].iter().find_map(|l| names.get(*l).and_then(filled)).or_else(|| names.values().find_map(filled))
}
