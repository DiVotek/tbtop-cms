//! What the cms reads off an admin `FieldBuilder`: kind, name, the translatable flag, a
//! `multiple` flag and a repeater's item fields. The PHP side reads the same off `Field`.

use serde_json::Value;
use tbtop_admin::dsl::{FieldBuilder, IntoNode};

/// The wire kind of the cms `blocks` field: a block list edited in the block editor.
pub const BLOCKS_KIND: &str = "blocks";

/// `$s->blocks('sidebar')`: a block list field for layouts.
pub fn blocks(name: impl Into<String>) -> FieldBuilder {
    FieldBuilder::custom(BLOCKS_KIND, name)
}

pub(crate) struct FieldInfo {
    pub kind: String,
    pub name: String,
    pub translatable: bool,
    pub multiple: bool,
    pub default: Option<Value>,
    pub children: Vec<FieldBuilder>,
}

pub(crate) fn info(field: &FieldBuilder) -> FieldInfo {
    let node = field.clone().into_node();
    let flag = |key: &str| node.options.get(key).and_then(Value::as_bool) == Some(true);
    FieldInfo {
        kind: field.kind().to_string(),
        name: field.name().to_string(),
        translatable: flag("translatable"),
        multiple: flag("multiple"),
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
