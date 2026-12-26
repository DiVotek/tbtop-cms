//! What the cms reads off an admin `FieldBuilder`: kind, name, the translatable and
//! `multiple` flags, a default and a repeater's item fields.

use serde_json::Value;
use tbtop_admin::dsl::{FieldBuilder, IntoNode};

/// The wire kind of a block list field, edited in the block editor.
pub const BLOCKS_KIND: &str = "blocks";

/// A block list field for a layout: `blocks("banner")`.
pub fn blocks(name: impl Into<String>) -> FieldBuilder {
    FieldBuilder::custom(BLOCKS_KIND, name)
}

/// The wire option naming a cms field type that rides on an admin kind (a `pages` field is
/// a `select` on the wire); field types are looked up by it before the wire kind.
pub const FIELD_MARKER: &str = "cmsField";

pub(crate) struct FieldInfo {
    pub kind: String,
    /// The field type key: the [`FIELD_MARKER`] option, else the wire kind.
    pub resolver: String,
    /// Whether the field carries a [`FIELD_MARKER`].
    pub marked: bool,
    pub name: String,
    pub translatable: bool,
    pub multiple: bool,
    /// A collection field's `single` flag.
    pub single: bool,
    pub default: Option<Value>,
    pub children: Vec<FieldBuilder>,
}

pub(crate) fn info(field: &FieldBuilder) -> FieldInfo {
    let node = field.clone().into_node();
    let flag = |key: &str| node.options.get(key).and_then(Value::as_bool) == Some(true);
    let marker = node.options.get(FIELD_MARKER).and_then(Value::as_str);
    FieldInfo {
        kind: field.kind().to_string(),
        resolver: marker.unwrap_or(field.kind()).to_string(),
        marked: marker.is_some(),
        name: field.name().to_string(),
        translatable: flag("translatable"),
        multiple: flag("multiple"),
        single: flag("single"),
        default: node.options.get("default").cloned(),
        children: field.nested_fields.clone(),
    }
}

/// Dotted paths of translatable fields, repeater items included (`items.question`).
pub(crate) fn translatable_paths(fields: &[FieldBuilder]) -> Vec<String> {
    let mut out = Vec::new();
    collect_paths(fields, "", &mut out);
    out
}

fn collect_paths(fields: &[FieldBuilder], prefix: &str, out: &mut Vec<String>) {
    for field in fields {
        let info = info(field);
        let path = if prefix.is_empty() { info.name.clone() } else { format!("{prefix}.{}", info.name) };
        if info.translatable {
            out.push(path.clone());
        }
        collect_paths(&info.children, &path, out);
    }
}
