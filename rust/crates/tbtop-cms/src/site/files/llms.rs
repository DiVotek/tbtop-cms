//! `llms.txt` per locale. A port of PHP `LlmsTxt` and `LlmsTxtPages`; the contact lines
//! (`site.contacts.*`) and host sections are not ported.

use std::collections::HashMap;

use serde_json::Value;

use super::super::{Discovery, Site, SiteError};
use crate::locale::Locales;
use crate::markdown::text as md;
use crate::seo::own;
use crate::store::{LanguageRow, PageRow};

const DEFAULT_PER_TYPE: usize = 50;
const MAX_PER_TYPE: usize = 500;

struct Link {
    name: String,
    url: String,
    notes: String,
}

/// The listed pages of one locale with their paths in it.
struct Listed {
    pages: Vec<PageRow>,
    paths: HashMap<i64, String>,
}

impl Site {
    pub(super) async fn llms_txt(
        &self,
        locales: &Locales,
        languages: &[LanguageRow],
        discovery: &Discovery,
        now: i64,
    ) -> Result<String, SiteError> {
        let settings = self.frontend_settings().await?;
        let localized = |key: &str| {
            let raw = settings.get(key);
            own::non_empty(own::localized(raw, &locales.locale))
                .unwrap_or_else(|| own::localized(raw, &locales.fallback))
        };
        let mut blocks = vec![format!("# {}", self.llms_site_name(settings.get("site.name")))];
        let summary = md::inline(
            &own::non_empty(localized("seo.llms_txt.summary")).unwrap_or_else(|| localized("seo.default_description")),
        );
        if !summary.is_empty() {
            blocks.push(format!("> {summary}"));
        }
        let intro = md::block(&localized("seo.llms_txt.intro"));
        if !intro.is_empty() {
            blocks.push(intro);
        }
        let per_type = settings
            .get("seo.llms_txt.per_type")
            .and_then(|v| v.as_u64().or_else(|| v.as_str().and_then(|s| s.parse().ok())))
            .filter(|n| *n >= 1)
            .map_or(DEFAULT_PER_TYPE, |n| (n as usize).min(MAX_PER_TYPE));
        let chosen: Option<Vec<String>> = settings
            .get("seo.llms_txt.types")
            .and_then(Value::as_array)
            .map(|types| types.iter().filter_map(Value::as_str).map(str::to_string).collect::<Vec<_>>())
            .filter(|types| !types.is_empty());

        let listed = self.llms_listed(locales, now).await?;
        let mut sections = Vec::new();
        for key in self.registries.page_types.keys() {
            if chosen.as_ref().is_some_and(|c| !c.contains(&key)) {
                continue;
            }
            let title = self.llms_type_title(&key, &locales.locale);
            if key == "article" {
                sections.extend(self.article_sections(&listed, &title, locales, discovery, per_type));
                continue;
            }
            let mut pages: Vec<&PageRow> = listed.pages.iter().filter(|p| p.page_type == key).collect();
            pages.sort_by_key(|p| tree_key(p, &listed.paths));
            let links = self.llms_links(&pages, &listed, locales, discovery, per_type);
            if !links.is_empty() {
                sections.push((title, links));
            }
        }
        sections.extend(self.llms_optional(locales, languages));
        blocks.extend(sections.iter().map(|(title, links)| section(title, links)));
        Ok(format!("{}\n", blocks.join("\n\n")))
    }

    fn llms_site_name(&self, name: Option<&Value>) -> String {
        let name = md::inline(name.and_then(Value::as_str).unwrap_or_default());
        if !name.is_empty() {
            return name;
        }
        let base = self.config.base_url();
        let host = base.split_once("://").map_or(base.as_str(), |(_, rest)| rest);
        host.split(['/', ':']).next().unwrap_or_default().to_string()
    }

    /// Live, indexable pages with a path in the locale (error pages left out).
    async fn llms_listed(&self, locales: &Locales, now: i64) -> Result<Listed, SiteError> {
        let pages = self.store.indexable_pages(now).await?;
        let ids: Vec<i64> = pages.iter().map(|p| p.id).collect();
        let paths = self.store.paths(&locales.locale, &ids).await?;
        let error = |p: &PageRow| p.system_key.as_deref().is_some_and(|k| k.starts_with("error_"));
        let pages = pages.into_iter().filter(|p| paths.contains_key(&p.id) && !error(p)).collect();
        Ok(Listed { pages, paths })
    }

    /// One section per category holding articles (newest first), then the rest.
    fn article_sections(
        &self,
        listed: &Listed,
        generic: &str,
        locales: &Locales,
        discovery: &Discovery,
        per_type: usize,
    ) -> Vec<(String, Vec<Link>)> {
        let articles: Vec<&PageRow> = listed.pages.iter().filter(|p| p.page_type == "article").collect();
        let mut categories: Vec<&PageRow> = listed
            .pages
            .iter()
            .filter(|c| c.page_type == "category" && articles.iter().any(|a| a.parent_id == Some(c.id)))
            .collect();
        categories.sort_by_key(|c| tree_key(c, &listed.paths));
        let mut sections = Vec::new();
        for category in &categories {
            let children = newest(articles.iter().copied().filter(|a| a.parent_id == Some(category.id)).collect());
            let links = self.llms_links(&children, listed, locales, discovery, per_type);
            if !links.is_empty() {
                let title = own::non_empty(own::first_text(category, &["name"], locales)).unwrap_or(generic.into());
                sections.push((title, links));
            }
        }
        let in_category = |a: &&PageRow| categories.iter().any(|c| a.parent_id == Some(c.id));
        let rest = newest(articles.iter().copied().filter(|a| !in_category(a)).collect());
        let links = self.llms_links(&rest, listed, locales, discovery, per_type);
        if !links.is_empty() {
            sections.push((generic.to_string(), links));
        }
        sections
    }

    fn llms_links(
        &self,
        pages: &[&PageRow],
        listed: &Listed,
        locales: &Locales,
        discovery: &Discovery,
        limit: usize,
    ) -> Vec<Link> {
        let link = |page: &&PageRow| {
            let path = listed.paths.get(&page.id)?;
            let url = if discovery.markdown {
                self.markdown_url(path, &locales.locale, &locales.fallback)
            } else {
                self.absolute(&self.url_path(path, &locales.locale, &locales.fallback))
            };
            Some(Link { name: own::label(page, locales), url, notes: own::description(page, locales) })
        };
        pages.iter().filter_map(link).take(limit).collect()
    }

    fn llms_optional(&self, locales: &Locales, languages: &[LanguageRow]) -> Option<(String, Vec<Link>)> {
        let strings = strings(&locales.locale);
        let mut links = vec![Link {
            name: strings.sitemap.into(),
            url: self.absolute("/sitemap.xml"),
            notes: strings.sitemap_notes.into(),
        }];
        for language in languages.iter().filter(|l| l.is_frontend_active && l.locale != locales.locale) {
            links.push(Link {
                name: language.name.clone(),
                url: self.absolute(&self.url_path("llms.txt", &language.locale, &locales.fallback)),
                notes: strings.language_notes.into(),
            });
        }
        Some(("Optional".into(), links))
    }

    /// The stock section title, else the type's label, else its key.
    fn llms_type_title(&self, key: &str, locale: &str) -> String {
        if let Some(title) = section_title(key, locale) {
            return title.into();
        }
        let registered = self.registries.page_types.get(key);
        registered.and_then(|t| t.page_type.label().map(str::to_string)).unwrap_or_else(|| key.to_string())
    }
}

fn newest(mut pages: Vec<&PageRow>) -> Vec<&PageRow> {
    pages.sort_by_key(|p| std::cmp::Reverse((p.published_at, p.id)));
    pages
}

/// Home first, then by depth, sort order and id; pages without a path last.
fn tree_key(page: &PageRow, paths: &HashMap<i64, String>) -> (u8, usize, i64, i64) {
    match paths.get(&page.id).map(|p| p.trim_matches('/')) {
        None => (2, 0, page.sort_order, page.id),
        Some("") => (0, 0, page.sort_order, page.id),
        Some(path) => (1, path.matches('/').count(), page.sort_order, page.id),
    }
}

fn section(title: &str, links: &[Link]) -> String {
    let mut lines = vec![format!("## {}", md::inline(title))];
    for link in links {
        let notes = md::inline(&link.notes);
        let notes = if notes.is_empty() { String::new() } else { format!(": {notes}") };
        lines.push(format!("- [{}]({}){notes}", md::link_text(&link.name), md::url(&link.url)));
    }
    lines.join("\n")
}

struct Strings {
    sitemap: &'static str,
    sitemap_notes: &'static str,
    language_notes: &'static str,
}

/// The stock strings. UI string localization is not ported in the spike.
fn strings(locale: &str) -> Strings {
    match locale {
        "uk" => Strings {
            sitemap: "Карта сайту",
            sitemap_notes: "Усі індексовані URL сайту",
            language_notes: "Цей файл іншою мовою",
        },
        _ => Strings {
            sitemap: "Sitemap",
            sitemap_notes: "Every indexable URL of the site",
            language_notes: "This file in another language",
        },
    }
}

fn section_title(key: &str, locale: &str) -> Option<&'static str> {
    Some(match (key, locale) {
        ("page", "uk") => "Сторінки",
        ("category", "uk") => "Категорії",
        ("article", "uk") => "Статті",
        ("page", _) => "Pages",
        ("category", _) => "Categories",
        ("article", _) => "Articles",
        _ => return None,
    })
}
