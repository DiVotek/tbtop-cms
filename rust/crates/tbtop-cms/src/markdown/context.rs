//! What a block's or a page type's `to_markdown` gets: the page, its locale and URL, and
//! helpers that escape stored text. A port of PHP `MarkdownContext`.

use serde_json::{Map, Value};

use super::text;
use crate::locale::Locales;
use crate::seo::own;
use crate::site::Site;
use crate::store::PageRow;

pub struct MarkdownContext {
    pub page: PageRow,
    pub locales: Locales,
    /// The page's canonical URL.
    pub url: String,
    /// The page's resolved type fields.
    pub fields: Map<String, Value>,
    /// The llms.txt per-type limit, which also caps child lists.
    pub per_type: usize,
    pub(crate) site: Site,
    pub(crate) now: i64,
    /// Whether page links point at markdown twins.
    pub(crate) markdown_links: bool,
}

impl MarkdownContext {
    pub fn locale(&self) -> &str {
        &self.locales.locale
    }

    pub fn field(&self, name: &str) -> Option<&Value> {
        self.fields.get(name)
    }

    /// Plain text as escaped paragraphs.
    pub fn text(&self, text: Option<&str>) -> String {
        text.map(text::text).unwrap_or_default()
    }

    pub fn escape(&self, text: &str) -> String {
        text::escape(text)
    }

    /// `## text` (`level` 2 is a block's own heading: the page heading is the only H1).
    pub fn heading(&self, text: &str, level: usize) -> String {
        text::heading(level, text)
    }

    pub fn link(&self, label: &str, url: &str) -> String {
        text::link(label, url)
    }

    pub fn list(&self, items: &[String]) -> String {
        text::list(items)
    }

    /// A stored richtext value as markdown.
    pub fn richtext(&self, value: &Value) -> String {
        crate::richtext::to_markdown(value)
    }

    /// The page's live, indexable children with a path in the locale, by sort order, then
    /// newest first, at most `limit`.
    pub async fn children(&self, limit: usize) -> Vec<PageRow> {
        let children = match self.site.store.children(self.page.id).await {
            Ok(children) => children,
            Err(e) => {
                tracing::warn!(page = self.page.id, error = %e, "markdown.children_failed");
                return Vec::new();
            }
        };
        let mut listed: Vec<PageRow> = children
            .into_iter()
            .filter(|p| p.is_live(self.now) && p.is_indexable != Some(false))
            .filter(|p| !p.system_key.as_deref().is_some_and(|k| k.starts_with("error_")))
            .collect();
        let ids: Vec<i64> = listed.iter().map(|p| p.id).collect();
        let paths = self.site.store.paths(self.locale(), &ids).await.unwrap_or_default();
        listed.retain(|p| paths.contains_key(&p.id));
        listed.sort_by_key(|p| (p.sort_order, std::cmp::Reverse((p.published_at, p.id))));
        listed.truncate(limit);
        listed
    }

    /// `[label](url): description` for a page, pointing at its markdown twin when twins are
    /// on; `None` without a path in the locale.
    pub async fn page_item(&self, page: &PageRow) -> Option<String> {
        let path = self.site.store.paths(self.locale(), &[page.id]).await.ok()?.remove(&page.id)?;
        let (locale, fallback) = (&self.locales.locale, &self.locales.fallback);
        let url = if self.markdown_links {
            self.site.markdown_url(&path, locale, fallback)
        } else {
            self.site.absolute(&self.site.url_path(&path, locale, fallback))
        };
        let notes = text::inline(&own::description(page, &self.locales));
        let link = text::link(&own::label(page, &self.locales), &url);
        Some(if notes.is_empty() { link } else { format!("{link}: {}", text::escape(&notes)) })
    }
}
