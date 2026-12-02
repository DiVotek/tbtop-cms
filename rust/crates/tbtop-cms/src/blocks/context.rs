use std::sync::Arc;

use serde_json::{Map, Value};
use tbtop_admin::dsl::FieldBuilder;

use super::Input;
use crate::forms;
use crate::loader::Loaders;
use crate::locale::Locales;
use crate::registry::Registries;
use crate::site::Site;
use crate::store::PageRow;

/// What a block can read while resolving: the locale, the page and its type fields, and
/// lookups (`page`, `link`) batched across every block of the request.
#[derive(Clone)]
pub struct ResolveContext {
    pub locales: Locales,
    pub page: Option<PageRow>,
    /// The page's resolved type fields, filled before its blocks resolve.
    pub fields: Map<String, Value>,
    pub(crate) site: Site,
    /// Unix seconds the request renders at (publish windows).
    pub(crate) now: i64,
    loaders: Arc<Loaders>,
}

impl ResolveContext {
    pub fn new(site: &Site, locales: Locales, page: Option<PageRow>, now: i64) -> Self {
        let loaders = Arc::new(Loaders::new(site.store.clone(), &locales.locale));
        Self { locales, page, fields: Map::new(), site: site.clone(), now, loaders }
    }

    /// The same request (locale, loaders) for another page, or for none (a layout).
    pub(crate) fn for_page(&self, page: Option<PageRow>) -> Self {
        Self { page, fields: Map::new(), ..self.clone() }
    }

    pub fn locale(&self) -> &str {
        &self.locales.locale
    }

    pub fn field(&self, name: &str) -> Option<&Value> {
        self.fields.get(name)
    }

    pub(crate) fn registries(&self) -> &Registries {
        &self.site.registries
    }

    /// The default resolve of `fields`, for a block that overrides `resolve` and adjusts
    /// the result (PHP `parent::resolve`).
    pub async fn resolve_fields(&self, fields: &[FieldBuilder], input: &Input) -> Map<String, Value> {
        forms::resolve(fields, input.as_map(), self).await
    }

    /// A published page, `None` when it is missing, a draft or outside its window.
    pub async fn page(&self, id: i64) -> Option<PageRow> {
        let found = self.loaders.pages.load(id).await.unwrap_or_else(|e| {
            tracing::warn!(id, error = %e, "cms.page_lookup_failed");
            None
        });
        found.filter(|p| p.is_live(self.now))
    }

    /// The page's site URL (`/uk/pro-nas`) in this locale; `None` without a slug there.
    pub async fn page_url(&self, id: i64) -> Option<String> {
        let path = self.loaders.paths.load(id).await.unwrap_or_else(|e| {
            tracing::warn!(id, error = %e, "cms.page_path_lookup_failed");
            None
        })?;
        Some(self.site.url_path(&path, &self.locales.locale, &self.locales.fallback))
    }
}

/// Page-level values a block's schema node may need.
pub struct SchemaContext {
    /// The page's canonical URL (`mainEntityOfPage`).
    pub url: String,
    pub locale: String,
}
