//! `sitemap.xml` (an index of chunks) and `sitemap-N.xml`. A port of PHP
//! `SitemapEntryBuilder` and `SitemapXmlRenderer`; the empty-archive filter is not ported.

use std::collections::HashMap;

use super::super::{Site, SiteError};
use crate::locale::Locales;
use crate::seo::atom;
use crate::store::{MediaRow, PageRow};

const DEFAULT_PER_CHUNK: usize = 1000;
const MAX_PER_CHUNK: usize = 50_000;

/// `sitemap-7.xml` → 7; numbered from 1, no leading zero.
pub(super) fn chunk_number(path: &str) -> Option<usize> {
    let digits = path.strip_prefix("sitemap-")?.strip_suffix(".xml")?;
    let valid =
        (1..=9).contains(&digits.len()) && !digits.starts_with('0') && digits.bytes().all(|b| b.is_ascii_digit());
    valid.then(|| digits.parse().ok()).flatten()
}

struct Entry {
    loc: String,
    lastmod: Option<String>,
    priority: String,
    /// `(locale, url)` in language order.
    alternates: Vec<(String, String)>,
    /// The page's own image (no site default), absolute.
    image: Option<String>,
}

impl Site {
    pub(super) async fn sitemap_index(&self, now: i64) -> Result<String, SiteError> {
        let (pages, per_chunk) = self.sitemap_pages(now).await?;
        let count = pages.len().div_ceil(per_chunk).max(1);
        let lastmod = atom(now).unwrap_or_default();
        let entries: String = (1..=count)
            .map(|n| {
                let loc = escape(&self.absolute(&format!("/sitemap-{n}.xml")));
                format!("<sitemap><loc>{loc}</loc><lastmod>{lastmod}</lastmod></sitemap>")
            })
            .collect();
        Ok(format!(
            "<?xml version=\"1.0\"?>\n<sitemapindex xmlns=\"http://www.sitemaps.org/schemas/sitemap/0.9\">{entries}</sitemapindex>\n"
        ))
    }

    /// `None` past the last chunk.
    pub(super) async fn sitemap_chunk(
        &self,
        chunk: usize,
        locales: &Locales,
        now: i64,
    ) -> Result<Option<String>, SiteError> {
        let (pages, per_chunk) = self.sitemap_pages(now).await?;
        if chunk > pages.len().div_ceil(per_chunk).max(1) {
            return Ok(None);
        }
        let slice: Vec<PageRow> = pages.into_iter().skip((chunk - 1) * per_chunk).take(per_chunk).collect();
        let entries = self.sitemap_entries(&slice, locales).await?;
        let urls: String = entries.iter().map(|e| url_xml(e, &locales.fallback)).collect();
        Ok(Some(format!(
            "<?xml version=\"1.0\"?>\n<urlset xmlns=\"http://www.sitemaps.org/schemas/sitemap/0.9\" \
             xmlns:xhtml=\"http://www.w3.org/1999/xhtml\" \
             xmlns:image=\"http://www.google.com/schemas/sitemap-image/1.1\">{urls}</urlset>\n"
        )))
    }

    /// The listed pages, and how many go in one chunk (the budget split across locales).
    async fn sitemap_pages(&self, now: i64) -> Result<(Vec<PageRow>, usize), SiteError> {
        let settings = self.frontend_settings().await?;
        let budget = settings
            .get("seo.sitemap_per_chunk")
            .and_then(|v| v.as_u64().or_else(|| v.as_str().and_then(|s| s.parse().ok())))
            .filter(|n| *n >= 1)
            .map_or(DEFAULT_PER_CHUNK, |n| (n as usize).min(MAX_PER_CHUNK));
        let frontend = self.store.languages().await?.iter().filter(|l| l.is_frontend_active).count();
        let pages = self.store.indexable_pages(now).await?;
        let pages = pages.into_iter().filter(|p| !is_error_page(p)).collect();
        Ok((pages, (budget / frontend.max(1)).max(1)))
    }

    async fn sitemap_entries(&self, pages: &[PageRow], locales: &Locales) -> Result<Vec<Entry>, SiteError> {
        let languages = self.store.languages().await?;
        let ids: Vec<i64> = pages.iter().map(|p| p.id).collect();
        let mut paths: Vec<(String, HashMap<i64, String>)> = Vec::new();
        for language in languages.iter().filter(|l| l.is_frontend_active) {
            paths.push((language.locale.clone(), self.store.paths(&language.locale, &ids).await?));
        }
        let images = self.sitemap_images(pages).await;
        let mut entries = Vec::new();
        for page in pages {
            let own: Vec<(&str, &String)> =
                paths.iter().filter_map(|(locale, map)| map.get(&page.id).map(|p| (locale.as_str(), p))).collect();
            let alternates: Vec<(String, String)> = own
                .iter()
                .map(|(locale, path)| {
                    (locale.to_string(), self.absolute(&self.url_path(path, locale, &locales.fallback)))
                })
                .collect();
            let default_path =
                own.iter().find(|(l, _)| *l == locales.fallback).or(own.first()).map(|(_, p)| p.as_str());
            let priority = priority(default_path);
            let lastmod = page.updated_at.and_then(atom);
            entries.extend(alternates.iter().map(|(_, loc)| Entry {
                loc: loc.clone(),
                lastmod: lastmod.clone(),
                priority: priority.clone(),
                alternates: alternates.clone(),
                image: images.get(&page.id).cloned(),
            }));
        }
        Ok(entries)
    }

    /// `page_id → absolute URL` of each page's own image, read in one store call.
    async fn sitemap_images(&self, pages: &[PageRow]) -> HashMap<i64, String> {
        let refs: Vec<(i64, i64)> = pages
            .iter()
            .filter_map(|p| Some((p.id, crate::media::media_id(&crate::seo::image::own_reference(p)?)?)))
            .collect();
        let ids: Vec<i64> = refs.iter().map(|(_, media)| *media).collect();
        let rows: HashMap<i64, MediaRow> = self.media_rows(&ids).await.into_iter().map(|m| (m.id, m)).collect();
        refs.into_iter()
            .filter_map(|(page, media)| {
                let url = self.media_url(rows.get(&media)?)?;
                Some((page, self.absolute_media_url(&url)))
            })
            .collect()
    }
}

fn is_error_page(page: &PageRow) -> bool {
    page.system_key.as_deref().is_some_and(|key| key.starts_with("error_"))
}

/// Home 1.0, then 0.2 less per level from 0.8, at least 0.3.
fn priority(path: Option<&str>) -> String {
    let priority = match path {
        Some("") => 1.0,
        path => {
            let depth = path.unwrap_or_default().trim_matches('/').matches('/').count() as f64;
            (0.8 - depth * 0.2).max(0.3)
        }
    };
    format!("{priority:.1}")
}

fn url_xml(entry: &Entry, default: &str) -> String {
    let mut xml = format!("<url><loc>{}</loc>", escape(&entry.loc));
    if let Some(lastmod) = &entry.lastmod {
        xml.push_str(&format!("<lastmod>{lastmod}</lastmod>"));
    }
    xml.push_str(&format!("<priority>{}</priority>", entry.priority));
    let x_default = entry.alternates.iter().find(|(l, _)| l == default).map(|(_, url)| ("x-default", url));
    let links = entry.alternates.iter().map(|(l, url)| (l.as_str(), url)).chain(x_default);
    for (hreflang, href) in links {
        xml.push_str(&format!(
            "<xhtml:link rel=\"alternate\" hreflang=\"{}\" href=\"{}\"/>",
            escape(hreflang),
            escape(href)
        ));
    }
    if let Some(image) = &entry.image {
        xml.push_str(&format!("<image:image><image:loc>{}</image:loc></image:image>", escape(image)));
    }
    xml.push_str("</url>");
    xml
}

fn escape(text: &str) -> String {
    text.replace('&', "&amp;").replace('<', "&lt;").replace('>', "&gt;").replace('"', "&quot;")
}
