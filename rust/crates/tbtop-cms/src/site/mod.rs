//! The public site: a request path → the Inertia props `Cms/Page` renders. A port of PHP
//! `PageController::props()` and the `ShareCmsProps` middleware.

mod breadcrumbs;
mod handler;
mod props;
mod shared;
pub(crate) mod spec;
mod system_pages;
mod urls;

use std::sync::Arc;

use serde_json::{Map, Value, json};

use crate::blocks::ResolveContext;
use crate::locale::Locales;
use crate::registry::Registries;
use crate::store::{ContentStore, PageRow, StoreError};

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
}

impl Default for SiteConfig {
    fn default() -> Self {
        Self { base_url: None, component: "Cms/Page".into(), root_kind: "Fragment".into(), debug: None }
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

/// A page answer: what the Inertia page object carries.
#[derive(Debug)]
pub struct PageAnswer {
    pub component: String,
    pub url: String,
    pub props: Map<String, Value>,
    /// The `Link` header: the page's markdown twin.
    pub link: String,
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
        let (locale, path) = urls::split_locale(uri, &languages, &default);
        let locales = Locales { locale, fallback: default, all: languages.iter().map(|l| l.locale.clone()).collect() };

        let id = self.store.page_id_by_path(&locales.locale, &path).await?.ok_or(SiteError::NotFound)?;
        let page = self.store.page(id).await?.filter(|p| p.is_live(now)).ok_or(SiteError::NotFound)?;

        let ctx = self.ctx(&locales, None, now);
        let mut props = Map::new();
        props.insert("cms".into(), self.shared(&ctx, &languages).await?);
        props.insert("errors".into(), json!({}));
        props.extend(self.page_props(&page, &ctx, &path, &languages).await?);

        let link = format!(
            "<{}>; rel=\"alternate\"; type=\"text/markdown\"",
            self.markdown_url(&path, &locales.locale, &locales.fallback)
        );
        Ok(PageAnswer { component: self.config.component.clone(), url: uri.to_string(), props, link })
    }

    fn ctx(&self, locales: &Locales, page: Option<PageRow>, now: i64) -> ResolveContext {
        ResolveContext::new(self, locales.clone(), page, now)
    }
}
