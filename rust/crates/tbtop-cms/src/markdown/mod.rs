//! Markdown for agents: a page's markdown twin (`/about.md`, `Accept: text/markdown`), the
//! text helpers, and the context a block's or page type's `to_markdown` gets.

mod context;
pub(crate) mod page;
pub mod text;

pub use context::MarkdownContext;

/// The markdown content type.
pub const CONTENT_TYPE: &str = "text/markdown; charset=utf-8";

/// `about.md` → `about`, `index.md` → the home path; `None` for another path.
pub fn suffix_path(path: &str) -> Option<String> {
    let path = path.trim_matches('/');
    let stem = path.strip_suffix(".md").filter(|stem| !stem.is_empty())?;
    Some(if stem == "index" { String::new() } else { stem.to_string() })
}

/// Whether `Accept` prefers markdown. A browser's `*/*` counts for HTML only; on equal
/// quality the type listed first wins, as agents send `text/markdown, text/html`. An
/// Inertia visit never gets markdown.
pub fn accepts(accept: Option<&str>, inertia: bool) -> bool {
    if inertia {
        return false;
    }
    let items = accept.unwrap_or_default().split(',').enumerate().filter_map(|(index, item)| {
        let mut parts = item.split(';').map(str::trim);
        let media = parts.next()?.to_lowercase();
        let quality = parts.filter_map(|p| p.strip_prefix("q=")).find_map(|q| q.parse::<f64>().ok()).unwrap_or(1.0);
        (!media.is_empty()).then_some((index, media, quality))
    });
    let mut markdown: Option<(usize, f64)> = None;
    let mut html: Option<(usize, f64)> = None;
    for (index, media, quality) in items {
        if media == "text/markdown" {
            markdown.get_or_insert((index, quality));
        } else if matches!(media.as_str(), "text/html" | "text/*" | "*/*") && html.is_none_or(|(_, q)| quality > q) {
            html = Some((index, quality));
        }
    }
    let Some((md_index, md_quality)) = markdown.filter(|(_, q)| *q > 0.0) else { return false };
    match html {
        None => true,
        Some((html_index, html_quality)) => {
            md_quality > html_quality || (md_quality == html_quality && md_index < html_index)
        }
    }
}
