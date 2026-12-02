//! The public site: a request path → the Inertia props `Cms/Page` renders. A port of PHP
//! `PageController::props()` and the `ShareCmsProps` middleware.

use std::sync::Arc;

use serde_json::{Map, Value, json};
use tbtop_admin::dsl::S;

use crate::block::ResolveContext;
use crate::content;
use crate::fields::translatable_paths;
use crate::layout;
use crate::locale::{Locales, is_blank};
use crate::registry::Registries;
use crate::seo;
use crate::spec;
use crate::store::{ContentStore, LanguageRow, PageRow, StoreError};

/// Site settings a host can change.
#[derive(Clone, Debug)]
pub struct SiteConfig {
    /// Absolute base URL, no trailing slash (`http://localhost`).
    pub base_url: String,
    /// Inertia component of a cms page.
    pub component: String,
    /// `type` of the render spec's root element.
    pub root_kind: String,
    pub debug: bool,
}

impl Default for SiteConfig {
    fn default() -> Self {
        Self {
            base_url: "http://localhost".into(),
            component: "Cms/Page".into(),
            root_kind: "Fragment".into(),
            debug: false,
        }
    }
}

/// The site's read side. Cheap to clone.
#[derive(Clone)]
pub struct Site {
    pub registries: Arc<Registries>,
    pub store: Arc<dyn ContentStore>,
    pub config: SiteConfig,
}

/// A page answer: what the Inertia page object carries.
#[derive(Debug)]
pub struct PageAnswer {
    pub component: String,
    pub url: String,
    pub props: Map<String, Value>,
    /// `Link` header: the markdown twin.
    pub link: Option<String>,
}

#[derive(Debug, thiserror::Error)]
pub enum SiteError {
    #[error("not found")]
    NotFound,
    #[error(transparent)]
    Store(#[from] StoreError),
}

impl Site {
    /// `GET {uri}` for a visitor (no preview), at `now` (Unix seconds).
    pub async fn page(&self, uri: &str, now: i64) -> Result<PageAnswer, SiteError> {
        let languages = self.store.languages().await?;
        let default = languages.iter().find(|l| l.is_default).map(|l| l.locale.clone()).unwrap_or_default();
        let (locale, path) = split_locale(uri, &languages, &default);
        let locales = Locales {
            locale: locale.clone(),
            fallback: default.clone(),
            all: languages.iter().map(|l| l.locale.clone()).collect(),
        };

        let id = self.store.page_id_by_path(&locale, &path).await?.ok_or(SiteError::NotFound)?;
        let page = self.store.page(id).await?.filter(|p| p.is_live(now)).ok_or(SiteError::NotFound)?;

        let mut props = Map::new();
        props.insert("cms".into(), self.shared(&locales, &languages).await?);
        props.insert("errors".into(), json!({}));
        let page_props = self.page_props(&page, &locales, &path, &languages, now).await?;
        props.extend(page_props);

        let link =
            format!("<{}>; rel=\"alternate\"; type=\"text/markdown\"", self.markdown_url(&path, &locale, &default));
        Ok(PageAnswer { component: self.config.component.clone(), url: uri.to_string(), props, link: Some(link) })
    }

    fn ctx(&self, locales: &Locales, page: Option<PageRow>) -> ResolveContext {
        ResolveContext::new(locales.clone(), page, self.registries.clone())
    }

    async fn page_props(
        &self,
        page: &PageRow,
        locales: &Locales,
        path: &str,
        languages: &[LanguageRow],
        now: i64,
    ) -> Result<Map<String, Value>, SiteError> {
        let registered = self.registries.page_types.get(&page.page_type);
        let mut ctx = self.ctx(locales, Some(page.clone()));
        if let Some(t) = &registered {
            ctx.fields = resolve_type_fields(t.page_type.as_ref(), page, &ctx);
        }
        let content = page.content.as_ref().and_then(Value::as_array).cloned().unwrap_or_default();
        let blocks = content::resolve(&content, &ctx);
        let layouts = self.store.layouts().await?;
        let layout = registered
            .as_ref()
            .and_then(|t| t.layout.clone())
            .and_then(|key| self.registries.layouts.get(&key).map(|l| (key, l)))
            .map(|(key, l)| {
                layout::for_site(&key, l.as_ref(), &layouts, &self.ctx(locales, None), &self.config.root_kind)
            });

        let text = |col: &str| page_text(page, col, locales);
        let page_json = json!({
            "id": page.id,
            "type": page.page_type,
            "subtype": page.subtype,
            "status": page.status,
            "name": text("name"),
            "title": text("title"),
            "heading": text("heading"),
            "summary": text("summary"),
            // Richtext → HTML is not ported in the spike: a filled body renders as "".
            "body": "",
            // Media URLs are not ported in the spike.
            "image": Value::Null,
            "fields": ctx.fields,
            "layout": layout,
        });

        let crumbs = self.breadcrumbs(page, locales, now).await?;
        let seo = seo::resolve(self, page, locales, languages, &blocks, now).await?;
        let mut out = Map::new();
        out.insert("page".into(), page_json);
        out.insert("render".into(), spec::assemble(&blocks, &self.config.root_kind));
        out.insert("seo".into(), seo);
        out.insert("breadcrumbs".into(), crumbs);
        out.insert("path".into(), json!(path));
        out.insert("isPreview".into(), json!(false));
        Ok(out)
    }

    /// The shared `cms` prop.
    async fn shared(&self, locales: &Locales, languages: &[LanguageRow]) -> Result<Value, SiteError> {
        let layouts = self.store.layouts().await?;
        let ctx = self.ctx(locales, None);
        let (shell, legacy) = match self.registries.layouts.get("shell") {
            Some(shell) => (
                layout::for_site("shell", shell.as_ref(), &layouts, &ctx, &self.config.root_kind),
                layout::legacy_blocks("shell", shell.as_ref(), &layouts, &ctx),
            ),
            None => (Value::Null, Value::Array(vec![])),
        };
        let frontend: Vec<Value> = languages
            .iter()
            .filter(|l| l.is_frontend_active)
            .map(|l| json!({ "locale": l.locale, "name": l.name, "is_default": l.is_default }))
            .collect();
        Ok(json!({
            "settings": self.frontend_settings().await?,
            "locale": locales.locale,
            "defaultLocale": locales.fallback,
            "languages": frontend,
            "shell": shell,
            "layout": legacy,
            // System pages are not ported in the spike; PHP sends `[]` when none has a URL.
            "systemPages": [],
            "debug": self.config.debug,
            "strings": { "previewBanner": preview_banner(&locales.locale) },
        }))
    }

    /// `site.*` and `seo.*` settings, JSON-decoded, plus the contact lists (empty: the
    /// Phones/Emails/Socials collections are not ported in the spike).
    pub(crate) async fn frontend_settings(&self) -> Result<Map<String, Value>, SiteError> {
        let mut out = Map::new();
        for (key, raw) in self.store.settings().await? {
            if !(key.starts_with("site.") || key.starts_with("seo.")) {
                continue;
            }
            let value = raw.as_deref().map_or(Ok(Value::Null), serde_json::from_str);
            match value {
                Ok(v) => {
                    out.insert(key, v);
                }
                Err(e) => tracing::warn!(key, error = %e, "settings.decode_failed"),
            }
        }
        for key in ["site.contacts.phones", "site.contacts.emails", "site.contacts.socials"] {
            out.insert(key.into(), json!([]));
        }
        Ok(out)
    }

    async fn breadcrumbs(&self, page: &PageRow, locales: &Locales, now: i64) -> Result<Value, SiteError> {
        let mut chain = Vec::new();
        let mut parent = page.parent_id;
        while let Some(id) = parent {
            let Some(p) = self.store.page(id).await? else { break };
            parent = p.parent_id;
            if p.is_live(now) {
                chain.insert(0, p);
            }
        }
        if let Some(home) = self.store.page_by_system_key("home").await?.filter(|h| h.is_live(now))
            && home.id != page.id
            && !chain.iter().any(|p| p.id == home.id)
        {
            chain.insert(0, home);
        }
        chain.push(page.clone());
        if chain.len() < 2 {
            return Ok(json!([]));
        }
        let ids: Vec<i64> = chain.iter().map(|p| p.id).collect();
        let paths = self.store.paths(&locales.locale, &ids).await?;
        let crumbs: Vec<Value> = chain
            .iter()
            .map(|p| {
                let path = paths.get(&p.id).cloned().unwrap_or_default();
                let label = first_text(p, &["name", "title"], locales);
                json!({ "label": label, "path": path, "url": self.url_path(&path, &locales.locale, &locales.fallback) })
            })
            .collect();
        Ok(Value::Array(crumbs))
    }

    /// PHP `PageUrl::build`: `/uk/path` off the default locale, `/path` on it.
    pub(crate) fn url_path(&self, path: &str, locale: &str, default: &str) -> String {
        let path = path.trim_matches('/');
        if !locale.is_empty() && locale != default {
            return if path.is_empty() { format!("/{locale}") } else { format!("/{locale}/{path}") };
        }
        format!("/{path}")
    }

    pub(crate) fn absolute(&self, url_path: &str) -> String {
        if url_path == "/" { self.config.base_url.clone() } else { format!("{}{url_path}", self.config.base_url) }
    }

    fn markdown_url(&self, path: &str, locale: &str, default: &str) -> String {
        let path = if path.is_empty() { "index".to_string() } else { path.to_string() };
        self.absolute(&format!("{}.md", self.url_path(&path, locale, default)))
    }
}

fn resolve_type_fields(
    page_type: &dyn crate::page_type::PageType,
    page: &PageRow,
    ctx: &ResolveContext,
) -> Map<String, Value> {
    let stored = page.fields.as_ref().and_then(Value::as_object).cloned().unwrap_or_default();
    let paths = translatable_paths(&page_type.fields(&S::new()));
    let input = ctx.locales.flatten(&stored, Some(&paths));
    page_type.resolve_fields(&input, ctx).unwrap_or_else(|e| {
        tracing::warn!(page = page.id, error = %e, "page.fields_resolve_failed");
        Map::new()
    })
}

/// A translatable column in the locale, else the default locale; `None` when blank.
pub(crate) fn page_text(page: &PageRow, column: &str, locales: &Locales) -> Option<String> {
    let map = page.translations(column);
    for candidate in [&locales.locale, &locales.fallback] {
        if let Some(v) = map.get(candidate.as_str())
            && !is_blank(v)
        {
            return v.as_str().map(str::to_string);
        }
    }
    None
}

fn first_text(page: &PageRow, columns: &[&str], locales: &Locales) -> String {
    for candidate in [&locales.locale, &locales.fallback] {
        for column in columns {
            if let Some(Value::String(s)) = page.translations(column).get(candidate.as_str())
                && !s.trim().is_empty()
            {
                return s.clone();
            }
        }
    }
    String::new()
}

/// `/uk/pro-nas` → (`uk`, `pro-nas`); a path without a known non-default prefix is the
/// default locale's.
fn split_locale(uri: &str, languages: &[LanguageRow], default: &str) -> (String, String) {
    let path = uri.split('?').next().unwrap_or("").trim_matches('/');
    let (first, rest) = path.split_once('/').unwrap_or((path, ""));
    let prefixed = languages.iter().any(|l| l.is_frontend_active && l.locale == first && l.locale != default);
    if prefixed { (first.to_string(), rest.to_string()) } else { (default.to_string(), path.to_string()) }
}

/// The stock preview banner text. Localization is not ported in the spike (candidate:
/// `laravel-rust-i18n` with its PHP lang-file converter).
fn preview_banner(locale: &str) -> &'static str {
    match locale {
        "uk" => "Попередній перегляд чернетки — сторінку не опубліковано.",
        _ => "Draft preview — this page is not published.",
    }
}
