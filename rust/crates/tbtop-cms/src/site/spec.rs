//! Resolved blocks → the json-render spec `<CmsRenderer>` walks. Port of `PageSpecAssembler`.

use serde_json::{Map, Value, json};

use crate::blocks::ResolvedBlock;

const ROOT_ID: &str = "$root";

pub fn assemble(blocks: &[ResolvedBlock], root_kind: &str) -> Value {
    let mut elements = Map::new();
    let mut children = Vec::new();
    for block in blocks {
        if block.id == ROOT_ID || elements.contains_key(&block.id) {
            tracing::warn!(id = %block.id, kind = %block.kind, "block.reserved_or_duplicate_id");
            continue;
        }
        children.push(Value::String(block.id.clone()));
        let props = match &block.props {
            Value::Array(a) if a.is_empty() => Value::Object(Map::new()),
            other => other.clone(),
        };
        elements.insert(block.id.clone(), json!({ "type": block.kind, "props": props }));
    }
    elements.insert(ROOT_ID.into(), json!({ "type": root_kind, "props": {}, "children": children }));
    json!({ "root": ROOT_ID, "elements": elements })
}
