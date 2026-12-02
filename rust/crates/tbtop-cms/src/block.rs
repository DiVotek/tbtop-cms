//! Blocks: a form for the editor and the props its React component gets.

use std::sync::Arc;

use serde::de::DeserializeOwned;
use serde::{Deserialize, Serialize};
use serde_json::{Map, Value};
use tbtop_admin::dsl::{FieldBuilder, S};

use crate::form_resolver;
use crate::locale::Locales;
use crate::registry::Registries;
use crate::store::PageRow;

/// A block kind. Register it with `#[tbtop_cms::block]` (kind from the struct name) or at
/// runtime through `Registries::blocks.register(kind, Arc::new(block))`.
///
/// ```ignore
/// #[tbtop_cms::block(kind = "faq")]
/// #[derive(Default)]
/// pub struct Faq;
///
/// impl Block for Faq {
///     fn form(&self, s: &S) -> Vec<FieldBuilder> {
///         fields![s.text("heading").translatable()]
///     }
/// }
/// ```
pub trait Block: Send + Sync + 'static {
    /// The editor form. Without a `resolve` override it also decides the props.
    fn form(&self, s: &S) -> Vec<FieldBuilder>;

    /// Name on the editor tab and in the picker; `None` = the kind as a headline.
    fn label(&self) -> Option<&str> {
        None
    }

    fn description(&self) -> Option<&str> {
        None
    }

    fn category(&self) -> Option<&str> {
        None
    }

    /// Props for the React component from the stored data, already flattened to the
    /// locale. Default: every field resolved by its kind (see `form_resolver`).
    fn resolve(&self, input: &Map<String, Value>, ctx: &ResolveContext) -> Result<Value, BlockError> {
        Ok(Value::Object(form_resolver::resolve(&self.form(&S::new()), input, ctx)))
    }

    /// This block's own schema.org node for the page's `seo.jsonLd`, from its resolved
    /// props; `None` publishes nothing.
    fn to_schema(&self, _props: &Value, _ctx: &SchemaContext) -> Option<Value> {
        None
    }
}

/// Page-level values a block's schema node may need.
pub struct SchemaContext {
    /// The page's canonical URL (`mainEntityOfPage`).
    pub url: String,
    pub locale: String,
}

/// A `resolve()` that failed: the page renders without the block (and logs why).
#[derive(Debug, thiserror::Error)]
#[error("{0}")]
pub struct BlockError(pub String);

impl From<serde_json::Error> for BlockError {
    fn from(e: serde_json::Error) -> Self {
        Self(e.to_string())
    }
}

/// Typed access to a block's input: `let input: HeroInput = typed_input(input)?;`.
pub fn typed_input<T: DeserializeOwned>(input: &Map<String, Value>) -> Result<T, BlockError> {
    Ok(serde_json::from_value(Value::Object(input.clone()))?)
}

/// Typed props: `props(HeroProps { .. })`.
pub fn props<T: Serialize>(props: T) -> Result<Value, BlockError> {
    Ok(serde_json::to_value(props)?)
}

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

/// One block ready for the site: `{id, kind, props}`.
#[derive(Clone, Debug, PartialEq, Serialize, Deserialize)]
pub struct ResolvedBlock {
    pub id: String,
    pub kind: String,
    pub props: Value,
}
