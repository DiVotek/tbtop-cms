//! Collections: kinds of records that are not pages (reviews, team members, vacancies).
//! The schema is code, like a block's form; the entries are `tbtop_entries` rows, edited on
//! the admin's Collections page and read on the site through a block's `collection` field or
//! [`ResolveContext::collection`]. A port of PHP `Tbtop\Cms\Collection`.
//!
//! ```ignore
//! #[collection] // key "reviews", from the type name
//! #[derive(Default)]
//! pub struct Reviews;
//!
//! impl Collection for Reviews {
//!     fn label(&self) -> &str { "Reviews" }
//!     fn fields(&self, s: &S) -> Vec<FieldBuilder> {
//!         fields![s.text("author").required(), s.textarea("quote").translatable(), pages("services")]
//!     }
//! }
//!
//! // In a block's form: the editor picks all, the latest N, those related to the page, or by hand.
//! fn form(&self, s: &S) -> Vec<FieldBuilder> {
//!     fields![collection("reviews", Reviews::KEY).label("Reviews").max(6)]
//! }
//! ```
//!
//! Built in: `phones`, `emails` and `socials`. Not ported: the site identity and contact
//! props they feed, entry events, the audit log.

mod built_in;
mod entries;
mod field;
mod pick;

use std::future::Future;

use serde_json::{Map, Value};
use tbtop_admin::dsl::{FieldBuilder, S};

use crate::BoxFuture;
use crate::blocks::ResolveContext;
use crate::forms;
use crate::page_refs::Pages;

pub use built_in::{Emails, Phones, Socials};
pub use entries::EntryForm;
pub(crate) use entries::load;
pub use field::{CollectionField, CollectionFieldExt, collection};
pub(crate) use pick::ids as pick_ids;
pub use pick::{CollectionValue, PickMode};

/// Field names the entry form keeps for itself.
pub const RESERVED_FIELDS: [&str; 3] = ["id", "status", "lock_version"];

/// A kind of entry. Register it with `#[collection]` or `registries.collections.register`.
pub trait Collection: Send + Sync + 'static {
    /// The plural name: its tab on the admin's Collections page.
    fn label(&self) -> &str;

    /// The name of one entry, for the create button.
    fn singular_label(&self) -> &str {
        self.label()
    }

    /// The entry form. Every field kind a block form takes works here; a `pages` field ties an
    /// entry to pages (see `related_field`).
    fn fields(&self, s: &S) -> Vec<FieldBuilder>;

    /// The field shown as the entry's name in the admin list and the pickers; the first
    /// field by default.
    fn title_field(&self) -> Option<String> {
        self.fields(&S::new()).first().map(|f| f.name().to_string())
    }

    /// The `pages` field the "related to this page" mode filters on; the first `pages` field
    /// by default.
    fn related_field(&self) -> Option<String> {
        self.fields(&S::new()).into_iter().find_map(|f| {
            let info = forms::info(&f);
            (info.resolver == <Pages as forms::FieldType>::KIND).then_some(info.name)
        })
    }

    /// One entry as the site gets it, from its values already in the locale. Every field
    /// resolves by its kind by default.
    fn resolve(
        &self,
        input: Map<String, Value>,
        ctx: &ResolveContext,
    ) -> impl Future<Output = Map<String, Value>> + Send {
        async move { forms::resolve(&self.fields(&S::new()), &input, ctx).await }
    }
}

/// [`Collection`] behind a pointer, for the registry.
pub trait AnyCollection: Send + Sync {
    fn label(&self) -> &str;
    fn singular_label(&self) -> &str;
    fn fields(&self, s: &S) -> Vec<FieldBuilder>;
    fn title_field(&self) -> Option<String>;
    fn related_field(&self) -> Option<String>;
    fn resolve<'a>(&'a self, input: Map<String, Value>, ctx: &'a ResolveContext) -> BoxFuture<'a, Map<String, Value>>;
}

impl<T: Collection> AnyCollection for T {
    fn label(&self) -> &str {
        Collection::label(self)
    }

    fn singular_label(&self) -> &str {
        Collection::singular_label(self)
    }

    fn fields(&self, s: &S) -> Vec<FieldBuilder> {
        Collection::fields(self, s)
    }

    fn title_field(&self) -> Option<String> {
        Collection::title_field(self)
    }

    fn related_field(&self) -> Option<String> {
        Collection::related_field(self)
    }

    fn resolve<'a>(&'a self, input: Map<String, Value>, ctx: &'a ResolveContext) -> BoxFuture<'a, Map<String, Value>> {
        Box::pin(Collection::resolve(self, input, ctx))
    }
}

/// Why a collection key or schema is refused: `[a-z][a-z0-9_-]*`, at most 64 characters, and
/// no field named after the entry's own columns.
pub fn check(key: &str, collection: &dyn AnyCollection) -> Result<(), String> {
    let mut chars = key.chars();
    let valid = key.len() <= 64
        && chars.next().is_some_and(|c| c.is_ascii_lowercase())
        && chars.all(|c| c.is_ascii_lowercase() || c.is_ascii_digit() || c == '_' || c == '-');
    if !valid {
        return Err("must match [a-z][a-z0-9_-]* and be at most 64 characters".into());
    }
    let fields = collection.fields(&S::new());
    match fields.iter().find(|f| RESERVED_FIELDS.contains(&f.name())) {
        Some(field) => Err(format!("has a field named [{}], which the entry form keeps for itself", field.name())),
        None => Ok(()),
    }
}
