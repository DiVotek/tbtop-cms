//! The page's schema.org node and its Open Graph type. A port of PHP `SchemaContext`,
//! `SchemaSelector` and the schema types (WebPage family, Article family, CollectionPage).

use serde_json::{Value, json};

use crate::store::PageRow;

/// What a schema node is built from.
pub(crate) struct SchemaContext {
    pub name: String,
    pub description: String,
    pub url: String,
    /// The og:image, absolute.
    pub image: Option<String>,
    /// ISO 8601, only while the page is live.
    pub published: Option<String>,
    pub modified: Option<String>,
}

/// Open Graph `og:type` and the `article:*` times.
pub(crate) struct OpenGraph {
    pub kind: &'static str,
    pub published: Option<String>,
    pub modified: Option<String>,
}

/// The schema type a page renders as: `seo.schema.type` when its type allows it, else the
/// type's first one; `WebPage` for an unregistered type.
pub(crate) fn select(page: &PageRow, allowed: Option<&[&'static str]>) -> &'static str {
    let Some(allowed) = allowed else { return "WebPage" };
    let stored = page.seo.as_ref().and_then(|s| s.get("schema")).and_then(|s| s.get("type")).and_then(Value::as_str);
    stored.and_then(|s| allowed.iter().find(|a| **a == s).copied()).or(allowed.first().copied()).unwrap_or("WebPage")
}

fn is_article(kind: &str) -> bool {
    matches!(kind, "Article" | "NewsArticle" | "BlogPosting")
}

pub(crate) fn open_graph(kind: &str, ctx: &SchemaContext) -> OpenGraph {
    if is_article(kind) {
        return OpenGraph { kind: "article", published: ctx.published.clone(), modified: ctx.modified.clone() };
    }
    OpenGraph { kind: "website", published: None, modified: None }
}

/// The type's node; `parts` are the `hasPart` entries of a CollectionPage.
pub(crate) fn build(kind: &str, ctx: &SchemaContext, parts: Vec<Value>) -> Value {
    let mut node = json!({ "@context": "https://schema.org", "@type": kind, "name": ctx.name, "url": ctx.url });
    if !ctx.description.is_empty() {
        node["description"] = json!(ctx.description);
    }
    if let Some(image) = &ctx.image {
        node["image"] = json!(image);
    }
    if let Some(published) = &ctx.published {
        node["datePublished"] = json!(published);
    }
    if let Some(modified) = &ctx.modified {
        node["dateModified"] = json!(modified);
    }
    if is_article(kind) {
        node["headline"] = json!(headline(&ctx.name));
        node["mainEntityOfPage"] = json!({ "@type": "WebPage", "@id": ctx.url });
    }
    if kind == "CollectionPage" && !parts.is_empty() {
        node["hasPart"] = Value::Array(parts);
    }
    node
}

/// At most 110 characters, cut at a word.
fn headline(name: &str) -> String {
    const MAX: usize = 110;
    if name.chars().count() <= MAX {
        return name.to_string();
    }
    let cut: String = name.chars().take(MAX + 1).collect();
    match cut.rfind(' ') {
        Some(space) => cut[..space].trim_end().to_string(),
        None => name.chars().take(MAX).collect::<String>().trim_end().to_string(),
    }
}
