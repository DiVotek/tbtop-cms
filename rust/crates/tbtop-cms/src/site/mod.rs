//! The public site: a request path → the Inertia props `Cms/Page` renders. A port of PHP
//! `PageController::props()` and the `ShareCmsProps` middleware.

mod answer;
mod breadcrumbs;
mod discovery;
mod errors;
mod files;
mod handler;
mod props;
mod redirects;
mod shared;
pub(crate) mod spec;
mod system_pages;
mod twin;
mod urls;

use std::sync::Arc;

use serde_json::{Map, Value, json};

use crate::blocks::ResolveContext;
use crate::locale::Locales;
use crate::registry::Registries;
use crate::store::{ContentStore, NotFoundHit, PageRow, StoreError};
use crate::submissions::FormsConfig;

pub use answer::{Answer, PageAnswer, SiteRequest, TextAnswer};
pub(crate) use discovery::Discovery;
pub use handler::show;

/// Site settings a host can change.
#[derive(Clone, Debug)]
pub struct SiteConfig {
    /// Absolute base URL, no trailing slash; `None` = the app's `APP_URL`.
    pub base_url: Option<String>,
    /// Inertia component of a cms page.
    pub component: String,
    /// `type` of the render spec's root element.
    pub root_kind: String,
    /// `cms.debug` (block errors shown on the page); `None` = the app's `APP_DEBUG`.
    pub debug: Option<bool>,
    /// Hosts an editor may redirect to (`tbtop-cms.redirects.allowed_external_hosts`).
    pub allowed_external_hosts: Vec<String>,
    pub forms: FormsConfig,
    /// The admin panel's path, for links in notifications (`/admin`). `TabletopAdmin::cms`
    /// gives its pages the panel's own prefix instead.
    pub admin_path: String,
    /// `(disk, URL base)` for media files: `public` → `/storage` by default. An external
    /// disk takes an absolute base (`https://cdn.example.com`).
    pub media_disks: Vec<(String, String)>,
    /// Path fragments the 404 log drops as scanner noise (`tbtop-cms.not_found.ignore`).
    pub not_found_ignore: Vec<String>,
    /// The languages `cms:install` seeds (PHP `tbtop-cms.languages.seed`), in sort order.
    pub languages: Vec<crate::store::LanguageRow>,
    /// The host's users table `cms:admin:*` reads and writes (PHP `tbtop-cms.admin.model`).
    pub users_table: String,
}

impl Default for SiteConfig {
    fn default() -> Self {
        Self {
            base_url: None,
            component: "Cms/Page".into(),
            root_kind: "Fragment".into(),
            debug: None,
            allowed_external_hosts: Vec::new(),
            forms: FormsConfig::default(),
            admin_path: "/admin".into(),
            media_disks: vec![("public".into(), "/storage".into())],
            not_found_ignore: crate::not_found::DEFAULT_IGNORE.iter().map(|s| s.to_string()).collect(),
            languages: crate::install::default_languages(),
            users_table: "users".into(),
        }
    }
}

impl SiteConfig {
    pub(crate) fn base_url(&self) -> String {
        match &self.base_url {
            Some(url) => url.clone(),
            None => laravel::config().app.url.trim_end_matches('/').to_string(),
        }
    }

    pub(crate) fn debug(&self) -> bool {
        self.debug.unwrap_or_else(|| laravel::config().app.debug)
    }
}

/// The site's read side. Cheap to clone; the provider binds one in the container.
#[derive(Clone)]
pub struct Site {
    pub registries: Arc<Registries>,
    pub store: Arc<dyn ContentStore>,
    pub config: SiteConfig,
}

#[derive(Debug, thiserror::Error)]
pub enum SiteError {
    #[error(transparent)]
    Store(#[from] StoreError),
    /// A form's validation could not run (a custom rule's check failed).
    #[error("form submit: {0}")]
    Submit(String),
    #[error("notifications: {0}")]
    Notification(String),
}

impl Site {
    /// `GET {uri}` for a visitor (no preview), at `now` (Unix seconds).
    pub async fn answer(&self, request: &SiteRequest, now: i64) -> Result<Answer, SiteError> {
        let languages = self.store.languages().await?;
        let default = languages.iter().find(|l| l.is_default).map(|l| l.locale.clone()).unwrap_or_default();
        let (locale, path) = urls::split_locale(request.path(), &languages, &default);
        let locales = Locales { locale, fallback: default, all: languages.iter().map(|l| l.locale.clone()).collect() };
        let discovery = Discovery::new(&self.frontend_settings().await?);
        if let Some(file) = self.site_file(request.path(), &locales, &discovery, now).await? {
            return Ok(file);
        }
        let ctx = self.ctx(&locales, None, now);

        let suffix = if discovery.markdown { crate::markdown::suffix_path(&path) } else { None };
        let wants_markdown = suffix.is_some()
            || (discovery.markdown && crate::markdown::accepts(request.accept.as_deref(), request.inertia));
        let path = suffix.unwrap_or(path);
        let page = self.live_page(&locales.locale, &path, now).await?;
        let Some(page) = page else {
            if let Some(redirect) = self.redirect(&path, &locales, request.query()).await? {
                return Ok(redirect);
            }
            let mut answer = self.not_found(request, &ctx, &languages).await?;
            answer.miss = Some(NotFoundHit {
                locale: locales.locale.clone(),
                path: path.clone(),
                referer: request.referer.clone(),
                user_agent: request.user_agent.clone(),
            });
            return Ok(Answer::Page(answer));
        };

        if wants_markdown {
            return self.markdown_answer(&page, &ctx, &languages, &discovery).await;
        }
        let mut props = Map::new();
        props.insert("cms".into(), self.shared(&ctx, &languages).await?);
        props.insert("errors".into(), json!({}));
        props.extend(self.page_props(&page, &ctx, &path, &languages).await?);
        let headers = self.advertise(&props, &path, &locales, &discovery);
        Ok(Answer::Page(PageAnswer {
            component: self.config.component.clone(),
            url: request.uri.clone(),
            props,
            status: 200,
            headers,
            miss: None,
        }))
    }

    async fn live_page(&self, locale: &str, path: &str, now: i64) -> Result<Option<PageRow>, SiteError> {
        let Some(id) = self.store.page_id_by_path(locale, path).await? else { return Ok(None) };
        Ok(self.store.page(id).await?.filter(|p| p.is_live(now)))
    }

    /// `X-Robots-Tag` from the page's own noindex verdict; `Link` to its markdown twin and
    /// its locale's llms.txt.
    fn advertise(
        &self,
        props: &Map<String, Value>,
        path: &str,
        locales: &Locales,
        discovery: &Discovery,
    ) -> Vec<(&'static str, String)> {
        let mut headers = Vec::new();
        if props["seo"]["noindex"] == json!(true) {
            headers.push(("x-robots-tag", "noindex".to_string()));
        }
        let mut links = Vec::new();
        if discovery.markdown {
            headers.push(("vary", "Accept".to_string()));
            let twin = self.markdown_url(path, &locales.locale, &locales.fallback);
            links.push(format!("<{twin}>; rel=\"alternate\"; type=\"text/markdown\""));
        }
        if discovery.llms {
            let llms = self.absolute(&self.url_path("llms.txt", &locales.locale, &locales.fallback));
            links.push(format!("<{llms}>; rel=\"describedby\"; type=\"text/plain\""));
        }
        if !links.is_empty() {
            headers.push(("link", links.join(", ")));
        }
        headers
    }

    fn ctx(&self, locales: &Locales, page: Option<PageRow>, now: i64) -> ResolveContext {
        ResolveContext::new(self, locales.clone(), page, now)
    }
}
