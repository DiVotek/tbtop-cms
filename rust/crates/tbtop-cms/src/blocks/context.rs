use std::sync::Arc;

use serde_json::{Map, Value};

use crate::locale::Locales;
use crate::registry::Registries;
use crate::store::PageRow;

/// What a block can read while resolving: the locale, the page and its type fields.
#[derive(Clone)]
pub struct ResolveContext {
    pub locales: Locales,
    pub page: Option<PageRow>,
    /// The page's resolved type fields, filled before its blocks resolve.
    pub fields: Map<String, Value>,
    pub(crate) registries: Arc<Registries>,
}

impl ResolveContext {
    pub fn new(locales: Locales, page: Option<PageRow>, registries: Arc<Registries>) -> Self {
        Self { locales, page, fields: Map::new(), registries }
    }

    pub fn locale(&self) -> &str {
        &self.locales.locale
    }

    pub fn field(&self, name: &str) -> Option<&Value> {
        self.fields.get(name)
    }
}

/// Page-level values a block's schema node may need.
pub struct SchemaContext {
    /// The page's canonical URL (`mainEntityOfPage`).
    pub url: String,
    pub locale: String,
}
