//! What a host file that declares blocks, field types, page types, layouts, settings
//! groups or collections needs:
//! `use tbtop_cms::prelude::*;`.

pub use serde_json::{Value, json};
pub use tbtop_admin::dsl::{FieldBuilder, S};
pub use tbtop_admin::fields;

pub use crate::admin::EditorContext;
pub use crate::collections::{CollectionFieldExt, PickMode, collection};
pub use crate::forms::{FieldType, blocks, field};
pub use crate::links::link;
pub use crate::markdown::MarkdownContext;
pub use crate::page_refs::pages;
pub use crate::store::LeadStatus;
pub use crate::submissions::{AnyFormBlock, FormBlock, Payload, Submission, SubmitContext, SubmitError, SubmitRules};
pub use crate::{
    Block, Collection, Input, Layout, PageType, ResolveContext, ResolveError, SchemaContext, SettingsGroup, block,
    collection, field_type, layout, page_type, settings_group,
};
pub use laravel::validation::Rule;
