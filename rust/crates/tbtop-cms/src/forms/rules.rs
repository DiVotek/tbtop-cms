//! One rule per scalar field kind.

use serde_json::{Map, Value, json};

use super::FieldInfo;
use crate::locale::is_blank;

/// Admin kinds resolved by the rules below; [`scalar`]'s default is a trimmed string.
const BUILT_IN: [&str; 24] = [
    "text",
    "textarea",
    "password",
    "otp",
    "number",
    "slider",
    "date",
    "datetime",
    "time",
    "daterange",
    "boolean",
    "checkbox",
    "checkboxlist",
    "radio",
    "togglebuttons",
    "select",
    "tags",
    "colorpicker",
    "keyvalue",
    "slug",
    "upload",
    "relation",
    "media",
    "collection",
];

/// Whether the rules know the field's kind; a field with sub-fields passes through as is.
pub(super) fn is_built_in(field: &FieldInfo) -> bool {
    !field.children.is_empty() || BUILT_IN.contains(&field.kind.as_str())
}

pub(super) fn scalar(field: &FieldInfo, value: &Value) -> Value {
    let kind = field.kind.as_str();
    match kind {
        _ if !field.children.is_empty() => value.clone(),
        "media" | "collection" => unported(field, value),
        "number" | "slider" => number(value),
        "boolean" | "checkbox" => Value::Bool(truthy(value)),
        "daterange" => daterange(value),
        "checkboxlist" | "tags" => string_list(value),
        "select" | "togglebuttons" | "upload" if field.multiple => string_list(value),
        "keyvalue" => keyvalue(value),
        _ => trimmed(value),
    }
}

/// Media (the library) and collections are not ported: a list kind resolves to `[]`,
/// a single one to null.
fn unported(field: &FieldInfo, value: &Value) -> Value {
    if !is_blank(value) {
        tracing::warn!(kind = field.kind, "forms: field kind not ported in the spike, resolved empty");
    }
    let single = field.kind == "collection" && field.single || field.kind == "media" && !field.multiple;
    if single { Value::Null } else { Value::Array(vec![]) }
}

/// PHP `(string)` of a scalar; `None` for arrays and null.
pub fn php_string(value: &Value) -> Option<String> {
    match value {
        Value::String(s) => Some(s.clone()),
        Value::Bool(true) => Some("1".into()),
        Value::Bool(false) => Some(String::new()),
        Value::Number(n) => Some(n.to_string()),
        _ => None,
    }
}

fn blank_to_null(s: &str) -> Value {
    if s.is_empty() { Value::Null } else { Value::String(s.to_string()) }
}

fn trimmed(value: &Value) -> Value {
    php_string(value).map_or(Value::Null, |s| blank_to_null(s.trim()))
}

fn number(value: &Value) -> Value {
    match value {
        Value::Number(_) => value.clone(),
        Value::String(s) => {
            let t = s.trim();
            t.parse::<i64>().map(Value::from).or_else(|_| t.parse::<f64>().map(Value::from)).unwrap_or(Value::Null)
        }
        _ => Value::Null,
    }
}

/// PHP `filter_var($v, FILTER_VALIDATE_BOOLEAN)`.
fn truthy(value: &Value) -> bool {
    match value {
        Value::Bool(b) => *b,
        Value::Number(n) => n.as_f64() == Some(1.0),
        Value::String(s) => matches!(s.trim().to_lowercase().as_str(), "1" | "true" | "on" | "yes"),
        _ => false,
    }
}

fn daterange(value: &Value) -> Value {
    let part = |k: &str| value.get(k).and_then(Value::as_str).map_or(Value::Null, |s| blank_to_null(s.trim()));
    json!({ "from": part("from"), "to": part("to") })
}

fn string_list(value: &Value) -> Value {
    let items = match value {
        Value::Array(a) => a.clone(),
        Value::Object(o) => o.values().cloned().collect(),
        _ => vec![],
    };
    let strings = items.iter().filter_map(php_string).map(|s| s.trim().to_string()).filter(|s| !s.is_empty());
    Value::Array(strings.map(Value::String).collect())
}

fn keyvalue(value: &Value) -> Value {
    let mut out = Map::new();
    for (k, v) in value.as_object().into_iter().flatten() {
        if let Some(s) = php_string(v) {
            out.insert(k.clone(), Value::String(s));
        }
    }
    Value::Object(out)
}

/// A value a blank repeater row holds; a daterange resolves to all-null keys, not null.
pub(super) fn is_empty(value: &Value) -> bool {
    match value {
        Value::Null | Value::Bool(false) => true,
        Value::Array(a) => a.is_empty(),
        Value::Object(o) => o.is_empty() || o.values().all(Value::is_null),
        _ => false,
    }
}
