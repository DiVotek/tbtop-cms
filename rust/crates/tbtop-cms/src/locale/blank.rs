//! Blank values: what an editor left empty. A port of PHP `BlankValue`.

use serde_json::{Map, Value};

/// A value an editor left empty: null, whitespace, `[]`/`{}`, or an empty richtext document.
pub fn is_blank(value: &Value) -> bool {
    match value {
        Value::Null => true,
        Value::String(s) => s.trim().is_empty(),
        Value::Array(a) => a.is_empty(),
        Value::Object(o) => o.is_empty() || is_blank_document(o),
        _ => false,
    }
}

fn is_blank_document(doc: &Map<String, Value>) -> bool {
    let Some(children) = doc.get("root").and_then(|r| r.get("children")).and_then(Value::as_array) else {
        return false;
    };
    children.iter().all(|p| {
        p.get("type").and_then(Value::as_str) == Some("paragraph")
            && p.get("children").and_then(Value::as_array).is_none_or(|inl| inl.iter().all(is_blank_inline))
    })
}

fn is_blank_inline(inline: &Value) -> bool {
    match inline.get("type").and_then(Value::as_str) {
        Some("linebreak") => true,
        Some("text") => {
            inline.get("text").map(scalar_text).is_none_or(|t| t.chars().all(|c| c.is_whitespace() || c == '\u{a0}'))
        }
        _ => false,
    }
}

fn scalar_text(v: &Value) -> String {
    match v {
        Value::String(s) => s.clone(),
        Value::Null => String::new(),
        other => other.to_string(),
    }
}
