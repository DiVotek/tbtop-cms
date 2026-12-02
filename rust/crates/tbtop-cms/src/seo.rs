//! The page's `seo` prop. Spike scope: the default path of PHP `SeoResolver` (no per-page
//! `seo` overrides beyond title/description, no title templates, no site identity node, no
//! OG image or favicon media, no verification tokens, no BreadcrumbList), enough to show
//! the shape and the block `to_schema()` hook. Everything it does not port it states below.

use chrono::{DateTime, Utc};
use serde_json::{Value, json};

use crate::block::{ResolvedBlock, SchemaContext};
use crate::locale::Locales;
use crate::site::{Site, SiteError, page_text};
use crate::store::{LanguageRow, PageRow};

pub(crate) async fn resolve(
    site: &Site,
    page: &PageRow,
    locales: &Locales,
    languages: &[LanguageRow],
    blocks: &[ResolvedBlock],
    _now: i64,
) -> Result<Value, SiteError> {
    let settings = site.frontend_settings().await?;
    let site_name = settings.get("site.name").and_then(Value::as_str).unwrap_or("").to_string();

    let alternates = alternates(site, page, languages, &locales.fallback).await?;
    let canonical = alternates
        .iter()
        .find(|(l, _)| *l == locales.locale)
        .map(|(_, url)| url.clone())
        .unwrap_or_else(|| site.config.base_url.clone());
    let x_default = alternates.iter().find(|(l, _)| *l == locales.fallback).map(|(_, u)| u.clone());

    let own_title = own(page, "title", locales).or_else(|| page_text(page, "title", locales)).unwrap_or_default();
    let own_description =
        own(page, "description", locales).or_else(|| page_text(page, "summary", locales)).unwrap_or_default();
    let og_locale = |locale: &str| languages.iter().find(|l| l.locale == locale).and_then(|l| l.og_locale.clone());
    let og_alternates: Vec<String> =
        alternates.iter().filter(|(l, _)| *l != locales.locale).filter_map(|(l, _)| og_locale(l)).collect();
    let indexing = settings.get("seo.indexing.enabled").and_then(Value::as_bool).unwrap_or(true);

    let mut json_ld = Vec::new();
    if !site_name.is_empty() {
        json_ld.push(json!({ "@context": "https://schema.org", "@type": "WebSite", "name": site_name, "url": site.config.base_url }));
    }
    json_ld.push(web_page(page, &own_title, &canonical, &own_description));
    let ctx = SchemaContext { url: canonical.clone(), locale: locales.locale.clone() };
    for block in blocks {
        if let Some(node) = site.registries.blocks.get(&block.kind).and_then(|b| b.to_schema(&block.props, &ctx)) {
            json_ld.push(node);
        }
    }

    Ok(json!({
        "title": own_title,
        "description": own_description,
        "canonical": canonical,
        "ogImage": null, "ogImageAlt": null, "ogImageType": null, "ogImageWidth": null, "ogImageHeight": null,
        "ogTitle": own_title,
        "ogDescription": own_description,
        "noindex": page.is_indexable == Some(false) || !indexing,
        "siteName": site_name,
        "ogType": "website",
        "ogUrl": canonical,
        "ogLocale": og_locale(&locales.locale),
        "ogLocaleAlternates": og_alternates,
        "articlePublishedTime": null, "articleModifiedTime": null, "articleAuthor": null,
        "twitterCard": "summary",
        "alternates": alternates.iter().map(|(l, u)| json!({ "locale": l, "url": u })).collect::<Vec<_>>(),
        "xDefault": x_default,
        "ownTitle": own_title,
        "ownDescription": own_description,
        "favicon": null,
        "verificationGoogle": null,
        "verificationBing": null,
        "jsonLd": json_ld,
    }))
}

/// A per-page `seo.{key}` override in the locale.
fn own(page: &PageRow, key: &str, locales: &Locales) -> Option<String> {
    let v = page.seo.as_ref()?.get(key)?;
    let v = match v {
        Value::Object(map) => locales.pick(map)?,
        other => other,
    };
    v.as_str().map(str::trim).filter(|s| !s.is_empty()).map(str::to_string)
}

/// Every frontend locale the page has a slug in, as `(locale, absolute URL)`.
async fn alternates(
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

fn web_page(page: &PageRow, name: &str, url: &str, description: &str) -> Value {
    let iso = |t: Option<i64>| {
        t.and_then(|s| DateTime::<Utc>::from_timestamp(s, 0)).map(|d| d.format("%Y-%m-%dT%H:%M:%S+00:00").to_string())
    };
    let mut node = json!({ "@context": "https://schema.org", "@type": "WebPage", "name": name, "url": url });
    if !description.is_empty() {
        node["description"] = json!(description);
    }
    if let Some(p) = iso(page.published_at) {
        node["datePublished"] = json!(p);
    }
    if let Some(m) = iso(page.updated_at) {
        node["dateModified"] = json!(m);
    }
    node
}
