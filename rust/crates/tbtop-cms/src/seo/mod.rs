//! The page's `seo` prop: title and description (own values, templates), canonical and
//! hreflang alternates, Open Graph, and JSON-LD (WebSite, BreadcrumbList, the page's
//! schema type, block nodes). A port of PHP `SeoResolver`.
//!
//! Not ported: verification tokens, the site identity
//! node (Organization/Person), canonical overrides, `{date}` in templates.

pub(crate) mod image;
pub(crate) mod own;
mod schema;
mod text;

use chrono::{DateTime, Utc};
use serde_json::{Map, Value, json};

use crate::blocks::{ResolvedBlock, SchemaContext as BlockSchemaContext};
use crate::locale::Locales;
use crate::site::{Discovery, Site, SiteError};
use crate::store::{LanguageRow, PageRow};

/// What the resolver reads besides the page.
pub(crate) struct SeoInput<'a> {
    pub locales: &'a Locales,
    pub languages: &'a [LanguageRow],
    pub blocks: &'a [ResolvedBlock],
    /// The page's breadcrumbs (`[{label, path, url}]`), the page last.
    pub trail: &'a Value,
    pub now: i64,
}

pub(crate) async fn resolve(site: &Site, page: &PageRow, input: SeoInput<'_>) -> Result<Value, SiteError> {
    let SeoInput { locales, languages, blocks, trail, now } = input;
    let settings = site.frontend_settings().await?;
    let site_name = settings.get("site.name").and_then(Value::as_str).unwrap_or_default().to_string();

    let alternates = alternates(site, page, languages, &locales.fallback).await?;
    let canonical = alternates
        .iter()
        .find(|(l, _)| *l == locales.locale)
        .map_or_else(|| site.config.base_url(), |(_, url)| url.clone());
    let x_default = alternates.iter().find(|(l, _)| *l == locales.fallback).map(|(_, u)| u.clone());

    let own_title = own::title(page, locales);
    let own_description = own::description(page, locales);
    let og_title =
        own::non_empty(own::localized(own::seo_value(page, "og_title"), &locales.locale)).unwrap_or(own_title.clone());
    let description = own::non_empty(own_description.clone())
        .unwrap_or_else(|| own::localized(settings.get("seo.default_description"), &locales.locale));
    let og_description = own::non_empty(own::localized(own::seo_value(page, "og_description"), &locales.locale))
        .unwrap_or(description.clone());

    let crumbs = trail.as_array().cloned().unwrap_or_default();
    let parent = crumbs.len().checked_sub(2).and_then(|i| crumbs[i]["label"].as_str()).unwrap_or_default();
    let templates = text::Templates { settings: &settings, locale: &locales.locale };

    let label = own::label(page, locales);
    let og_image = image::og_image(site, page, &settings).await;
    let iso = |t: Option<i64>| t.and_then(atom);
    let ctx = schema::SchemaContext {
        name: if label.is_empty() { og_title.clone() } else { label },
        description: og_description.clone(),
        url: canonical.clone(),
        image: og_image.as_ref().map(|i| i.url.clone()),
        published: if page.is_live(now) { iso(page.published_at) } else { None },
        modified: iso(page.updated_at),
    };
    let allowed = site.registries.page_types.get(&page.page_type).map(|t| t.page_type.schema_types().to_vec());
    let kind = schema::select(page, allowed.as_deref());
    let og = schema::open_graph(kind, &ctx);
    let parts = if kind == "CollectionPage" { collection_parts(site, page, locales, now).await? } else { Vec::new() };

    let mut json_ld = Vec::new();
    if !site_name.is_empty() {
        json_ld.push(json!({ "@context": "https://schema.org", "@type": "WebSite", "name": site_name, "url": site.config.base_url() }));
    }
    if let Some(list) = breadcrumb_list(site, &crumbs, &og_title, &canonical) {
        json_ld.push(list);
    }
    json_ld.push(schema::build(kind, &ctx, parts));
    let block_ctx = BlockSchemaContext { url: canonical.clone(), locale: locales.locale.clone() };
    json_ld.extend(blocks.iter().filter_map(|b| site.registries.blocks.get(&b.kind)?.schema(&b.props, &block_ctx)));

    let og_locale = |locale: &str| languages.iter().find(|l| l.locale == locale).and_then(|l| l.og_locale.clone());
    let indexing = Discovery::new(&settings).indexing;
    let twitter_card = match settings.get("seo.twitter_card").and_then(Value::as_str) {
        Some(card @ ("summary" | "summary_large_image")) => card.to_string(),
        _ if og_image.is_some() => "summary_large_image".into(),
        _ => "summary".into(),
    };

    let mut seo = Map::new();
    seo.insert("title".into(), json!(templates.title(page, &own_title, parent)));
    seo.insert("description".into(), json!(templates.description(page, &description, parent)));
    seo.insert("canonical".into(), json!(canonical));
    let og_image = og_image.unwrap_or_default();
    let blank = |s: String| (!s.is_empty()).then_some(s);
    seo.insert("ogImage".into(), json!(blank(og_image.url)));
    seo.insert("ogImageAlt".into(), json!(og_image.alt));
    seo.insert("ogImageType".into(), json!(og_image.mime));
    seo.insert("ogImageWidth".into(), json!(og_image.width));
    seo.insert("ogImageHeight".into(), json!(og_image.height));
    seo.insert("ogTitle".into(), json!(og_title));
    seo.insert("ogDescription".into(), json!(og_description));
    seo.insert("noindex".into(), json!(page.is_indexable == Some(false) || !indexing));
    seo.insert("siteName".into(), json!(site_name));
    seo.insert("ogType".into(), json!(og.kind));
    seo.insert("ogUrl".into(), json!(canonical));
    seo.insert("ogLocale".into(), json!(og_locale(&locales.locale)));
    let og_alternates: Vec<String> =
        alternates.iter().filter(|(l, _)| *l != locales.locale).filter_map(|(l, _)| og_locale(l)).collect();
    seo.insert("ogLocaleAlternates".into(), json!(og_alternates));
    seo.insert("articlePublishedTime".into(), json!(og.published));
    seo.insert("articleModifiedTime".into(), json!(og.modified));
    seo.insert("articleAuthor".into(), Value::Null);
    seo.insert("twitterCard".into(), json!(twitter_card));
    let list: Vec<Value> = alternates.iter().map(|(l, u)| json!({ "locale": l, "url": u })).collect();
    seo.insert("alternates".into(), json!(list));
    seo.insert("xDefault".into(), json!(x_default));
    seo.insert("ownTitle".into(), json!(own_title));
    seo.insert("ownDescription".into(), json!(own_description));
    let favicon = match settings.get("site.favicon") {
        Some(id) => site.media_row(id).await.and_then(|row| site.media_url(&row)),
        None => None,
    };
    seo.insert("favicon".into(), json!(favicon));
    for key in ["verificationGoogle", "verificationBing"] {
        seo.insert(key.into(), Value::Null);
    }
    seo.insert("jsonLd".into(), json!(json_ld));
    Ok(Value::Object(seo))
}

/// Unix seconds as PHP's `toAtomString()` in UTC (`2026-01-15T10:00:00+00:00`).
pub(crate) fn atom(seconds: i64) -> Option<String> {
    DateTime::<Utc>::from_timestamp(seconds, 0).map(|d| d.format("%Y-%m-%dT%H:%M:%S+00:00").to_string())
}

/// Every frontend locale the page has a slug in, as `(locale, absolute URL)`.
pub(crate) async fn alternates(
    site: &Site,
    page: &PageRow,
    languages: &[LanguageRow],
    default: &str,
) -> Result<Vec<(String, String)>, SiteError> {
    let mut out = Vec::new();
    for lang in languages.iter().filter(|l| l.is_frontend_active) {
        if let Some(path) = site.store.paths(&lang.locale, &[page.id]).await?.remove(&page.id) {
            out.push((lang.locale.clone(), site.absolute(&site.url_path(&path, &lang.locale, default))));
        }
    }
    Ok(out)
}

/// Ancestors from the trail, then the page; `None` for a trail of one.
fn breadcrumb_list(site: &Site, crumbs: &[Value], og_title: &str, canonical: &str) -> Option<Value> {
    let current = crumbs.last().and_then(|c| c["label"].as_str()).filter(|l| !l.is_empty()).unwrap_or(og_title);
    let mut items: Vec<(String, String)> = crumbs
        .iter()
        .take(crumbs.len().saturating_sub(1))
        .map(|c| (c["label"].as_str().unwrap_or_default().to_string(), site.absolute(c["url"].as_str().unwrap_or("/"))))
        .collect();
    items.push((current.to_string(), canonical.to_string()));
    if items.len() < 2 {
        return None;
    }
    let list: Vec<Value> = items
        .into_iter()
        .enumerate()
        .map(|(i, (name, url))| json!({ "@type": "ListItem", "position": i + 1, "name": name, "item": url }))
        .collect();
    Some(json!({ "@context": "https://schema.org", "@type": "BreadcrumbList", "itemListElement": list }))
}

/// A category's live, indexable children with a path in the locale (at most 100).
async fn collection_parts(site: &Site, page: &PageRow, locales: &Locales, now: i64) -> Result<Vec<Value>, SiteError> {
    let children: Vec<PageRow> = site
        .store
        .children(page.id)
        .await?
        .into_iter()
        .filter(|c| c.is_live(now) && c.is_indexable != Some(false))
        .take(100)
        .collect();
    let ids: Vec<i64> = children.iter().map(|c| c.id).collect();
    let paths = site.store.paths(&locales.locale, &ids).await?;
    Ok(children
        .iter()
        .filter_map(|child| {
            let name = own::label(child, locales);
            let path = paths.get(&child.id)?;
            (!name.is_empty()).then(|| {
                let url = site.absolute(&site.url_path(path, &locales.locale, &locales.fallback));
                json!({ "@type": "WebPage", "name": name, "url": url })
            })
        })
        .collect())
}
