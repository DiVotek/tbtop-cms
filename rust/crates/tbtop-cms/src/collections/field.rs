//! The `collection` field: a block field that lists a collection's entries. It stores
//! `{mode, limit, ids}`; the site gets `[{id, ...fields}]` of the published entries, or one
//! entry (or null) when `single`. A port of PHP `CollectionField` and `EntryPicker`.

use serde_json::{Value, json};
use tbtop_admin::dsl::{FieldBuilder, IntoNode, S};

use super::pick::{self, CollectionValue, PickMode};
use crate::admin::EditorContext;
use crate::blocks::{ResolveContext, ResolveError};
use crate::forms::FieldType;

/// A collection field named `name` listing the entries of `collection` (its key).
pub fn collection(name: impl Into<String>, collection: &str) -> FieldBuilder {
    FieldBuilder::custom(CollectionField::KIND, name).set("collection", collection)
}

/// The options of a [`collection`] field.
pub trait CollectionFieldExt {
    /// One entry or null instead of a list.
    fn single(self) -> Self;
    /// At most `count` entries, whatever the mode.
    fn max(self, count: u32) -> Self;
    /// The modes the editor may pick from, the first being the default.
    fn modes(self, modes: impl IntoIterator<Item = PickMode>) -> Self;
}

impl CollectionFieldExt for FieldBuilder {
    fn single(self) -> Self {
        self.set("single", true)
    }

    fn max(self, count: u32) -> Self {
        self.set("max", count.max(1))
    }

    fn modes(self, modes: impl IntoIterator<Item = PickMode>) -> Self {
        let mut list: Vec<&str> = Vec::new();
        for mode in modes {
            if !list.contains(&mode.as_str()) {
                list.push(mode.as_str());
            }
        }
        self.set("modes", json!(list))
    }
}

/// The `collection` field type.
#[derive(Default)]
pub struct CollectionField;

/// What the field's options say.
struct Options {
    key: String,
    single: bool,
    max: Option<usize>,
    modes: Option<Vec<PickMode>>,
}

impl Options {
    fn of(field: &FieldBuilder) -> Self {
        let node = field.clone().into_node();
        let opt = |key: &str| node.options.get(key).cloned().unwrap_or(Value::Null);
        let modes =
            opt("modes").as_array().map(|a| a.iter().filter_map(Value::as_str).filter_map(PickMode::parse).collect());
        Self {
            key: opt("collection").as_str().unwrap_or_default().to_string(),
            single: opt("single") == Value::Bool(true),
            max: opt("max").as_u64().map(|m| m as usize),
            modes,
        }
    }

    /// 1 when single, else `max`.
    fn cap(&self) -> Option<usize> {
        if self.single { Some(1) } else { self.max }
    }

    /// The declared modes (all by default), less "related" when the collection has no
    /// `pages` field to relate by; "manual" when nothing is left.
    fn allowed(&self, has_relation: bool) -> Vec<PickMode> {
        let declared = self.modes.clone().unwrap_or_else(|| PickMode::ALL.to_vec());
        let modes: Vec<PickMode> = declared.into_iter().filter(|m| *m != PickMode::Related || has_relation).collect();
        if modes.is_empty() { vec![PickMode::Manual] } else { modes }
    }
}

impl FieldType for CollectionField {
    const KIND: &'static str = "collection";
    type Stored = Value;
    type Prop = Value;

    fn field(_s: &S, name: &str) -> FieldBuilder {
        FieldBuilder::custom(Self::KIND, name)
    }

    async fn resolve(
        &self,
        value: Option<Value>,
        field: &FieldBuilder,
        ctx: &ResolveContext,
    ) -> Result<Value, ResolveError> {
        let options = Options::of(field);
        let Some(target) = ctx.registries().collections.get(&options.key) else {
            tracing::warn!(collection = options.key, "cms.collection_unknown");
            return Ok(if options.single { Value::Null } else { json!([]) });
        };
        let related = target.related_field();
        let picked = CollectionValue::from(&value.unwrap_or(Value::Null), &options.allowed(related.is_some()));
        let entries = ctx.collection(&options.key).await;
        let mut list = match picked.mode {
            PickMode::All => entries.to_vec(),
            PickMode::Latest => pick::latest(&entries, picked.limit),
            PickMode::Related => pick::related_to(&entries, related.as_deref(), ctx.page.as_ref().map(|p| p.id)),
            PickMode::Manual => pick::only(&entries, &picked.ids),
        };
        if let Some(cap) = options.cap() {
            list.truncate(cap);
        }
        let list: Vec<Value> = list.into_iter().map(Value::Object).collect();
        Ok(match options.single {
            true => list.into_iter().next().unwrap_or(Value::Null),
            false => Value::Array(list),
        })
    }

    async fn editor(&self, field: FieldBuilder, ctx: &EditorContext) -> FieldBuilder {
        let options = Options::of(&field);
        let Some(target) = ctx.site.registries.collections.get(&options.key) else { return field };
        let allowed: Vec<&str> = options.allowed(target.related_field().is_some()).iter().map(|m| m.as_str()).collect();
        let cap = options.cap();
        let endpoint = format!("{}/entry-search", ctx.site.config.admin_path.trim_end_matches('/'));
        field
            .set("searchEndpoint", endpoint)
            .set("allowedModes", json!(allowed))
            .set("cap", json!(cap))
            .set("defaultLimit", cap.unwrap_or(usize::MAX).min(CollectionValue::DEFAULT_LIMIT))
            .set("collectionLabel", target.label())
            .set(
                "labels",
                json!({ "all": "All", "latest": "Latest", "related": "Related to the page", "manual": "Pick by hand" }),
            )
            .set("limitLabel", "How many")
            .set("searchPlaceholder", "Search…")
            .set("emptyText", "Nothing found.")
            .set("addLabel", "Add")
            .set("removeLabel", "Remove")
    }
}
