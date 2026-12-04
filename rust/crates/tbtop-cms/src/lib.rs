//! tbtop cms for Laravel for Rust (spike).
//!
//! A host declares blocks, page types and layouts as plain structs with an attribute, and
//! registers [`CmsServiceProvider`]; the provider collects them at boot and serves the
//! site's pages as Inertia props.
//!
//! ```ignore
//! use tbtop_cms::prelude::*;
//!
//! #[block(kind = "faq")]
//! #[derive(Default)]
//! pub struct FaqBlock;
//!
//! impl Block for FaqBlock {
//!     fn form(&self, s: &S) -> Vec<FieldBuilder> {
//!         fields![s.text("heading").translatable()]
//!     }
//! }
//! ```

extern crate self as tbtop_cms;

pub mod access;
pub mod admin;
pub mod api;
pub mod blocks;
pub mod collections;
pub mod forms;
pub mod health;
pub mod install;
pub mod lang;
pub mod layouts;
pub mod links;
mod loader;
pub mod locale;
pub mod markdown;
pub mod media;
pub mod not_found;
pub mod notifications;
pub mod page_refs;
pub mod page_types;
pub mod prelude;
mod provider;
pub mod redirects;
pub mod registry;
pub mod richtext;
mod seo;
pub mod settings;
pub mod site;
pub mod store;
pub mod submissions;

pub use blocks::{Block, Input, ResolveContext, ResolveError, ResolvedBlock, SchemaContext};
pub use collections::Collection;
pub use layouts::Layout;
pub use page_types::PageType;
pub use provider::CmsServiceProvider;
pub use registry::Registries;
pub use settings::SettingsGroup;
pub use site::{Site, SiteConfig};
pub use tbtop_cms_macros::{block, collection, field_type, layout, page_type, settings_group};

#[doc(hidden)]
pub mod __private {
    pub use inventory;

    pub use crate::registry::{
        BlockEntry, CollectionEntry, FieldTypeEntry, LayoutEntry, PageTypeEntry, SettingsGroupEntry,
    };
    pub use crate::submissions::{FormOf, Make, MakeBlock, MakeForm};
}

/// A boxed `Send` future: what the object-safe registry traits return.
pub type BoxFuture<'a, T> = std::pin::Pin<Box<dyn std::future::Future<Output = T> + Send + 'a>>;
