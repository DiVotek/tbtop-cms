//! tbtop cms core for Laravel for Rust (spike).
//!
//! Blocks, page types and layouts are plain structs with an attribute:
//!
//! ```ignore
//! #[tbtop_cms::block(kind = "faq")]
//! #[derive(Default)]
//! pub struct Faq;
//! impl tbtop_cms::Block for Faq { /* form(), resolve() */ }
//! ```
//!
//! [`CmsServiceProvider`] collects them at boot into [`Registries`], which also take entries
//! at runtime, and serves the site's pages as Inertia props.

extern crate self as tbtop_cms;

pub mod admin;
pub mod block;
pub mod builtin;
pub mod content;
pub mod fields;
pub mod form_resolver;
pub mod layout;
pub mod locale;
pub mod page_type;
pub mod provider;
pub mod registry;
mod seo;
pub mod site;
pub mod spec;
pub mod store;

pub use block::{Block, BlockError, ResolveContext, ResolvedBlock, SchemaContext};
pub use layout::Layout;
pub use page_type::PageType;
pub use provider::CmsServiceProvider;
pub use registry::{BlockEntry, Discover, LayoutEntry, PageTypeEntry, Registries, RegistryError};
pub use site::{Site, SiteConfig};
pub use tbtop_cms_macros::{block, layout, page_type};

#[doc(hidden)]
pub mod __private {
    pub use inventory;
}
