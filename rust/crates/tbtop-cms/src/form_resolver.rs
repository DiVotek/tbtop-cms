//! Props from a form: each field resolved by its kind. A port of PHP `FormResolver`.
//!
//! Input is untrusted editor data already flattened to the locale; every rule checks the
//! value's type and yields null (or an empty list) instead of passing junk through.
//!
//! Spike gaps (each logs and yields null): `media`, `link`, `pages`, `collection` and
//! `richtext` need resolvers (media URLs, page lookups, Lexical → HTML) not ported yet.

use serde_json::{Map, Value};
use tbtop_admin::dsl::FieldBuilder;

use crate::block::ResolveContext;
use crate::content;
use crate::fields::{self, BLOCKS_KIND, FieldInfo};
use crate::locale::is_blank;

pub fn resolve(fields: &[FieldBuilder], input: &Map<String, Value>, ctx: &ResolveContext) -> Map<String, Value> {
    let mut out = Map::new();
    for field in fields {
        let info = fields::info(field);
        let value = input.get(&info.name).unwrap_or(&Value::Null);
        out.insert(info.name.clone(), rule(&info, value, ctx));
    }
    out
}

fn rule(f: &FieldInfo, v: &Value, ctx: &ResolveContext) -> Value {
    let kind = f.kind.as_str();
    match kind {
        BLOCKS_KIND => blocks(v, ctx),
        "repeater" => Value::Array(rows(&f.children, v, ctx)),
        _ if !f.children.is_empty() => v.clone(),
        "richtext" | "media" | "link" | "pages" | "collection" => unported(kind, v),
        "number" | "slider" => number(v),
        "boolean" | "checkbox" => Value::Bool(truthy(v)),
        "daterange" => daterange(v),
        "checkboxlist" | "tags" => string_list(v),
        "select" | "togglebuttons" | "upload" if f.multiple => string_list(v),
        "keyvalue" => keyvalue(v),
        _ => trimmed(v),
    }
}

fn blocks(v: &Value, ctx: &ResolveContext) -> Value {
    let list = v.as_array().cloned().unwrap_or_default();
    let resolved = content::resolve(&list, ctx);
    serde_json::to_value(resolved).unwrap_or(Value::Array(vec![]))
}

fn unported(kind: &str, v: &Value) -> Value {
    if !is_blank(v) {
        tracing::warn!(kind, "form_resolver: field kind not ported in the spike, resolved to null");
    }
    if kind == "pages" { Value::Array(vec![]) } else { Value::Null }
}

/// PHP `(string)` of a scalar; `None` for arrays and null.
pub fn php_string(v: &Value) -> Option<String> {
    match v {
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

fn trimmed(v: &Value) -> Value {
    php_string(v).map_or(Value::Null, |s| blank_to_null(s.trim()))
}

fn number(v: &Value) -> Value {
    match v {
        Value::Number(_) => v.clone(),
        Value::String(s) => {
            let t = s.trim();
            t.parse::<i64>().map(Value::from).or_else(|_| t.parse::<f64>().map(Value::from)).unwrap_or(Value::Null)
        }
        _ => Value::Null,
    }
}

/// PHP `filter_var($v, FILTER_VALIDATE_BOOLEAN)`.
fn truthy(v: &Value) -> bool {
    match v {
        Value::Bool(b) => *b,
        Value::Number(n) => n.as_f64() == Some(1.0),
        Value::String(s) => matches!(s.trim().to_lowercase().as_str(), "1" | "true" | "on" | "yes"),
        _ => false,
    }
}

fn daterange(v: &Value) -> Value {
    let part = |k: &str| v.get(k).and_then(Value::as_str).map_or(Value::Null, |s| blank_to_null(s.trim()));
    serde_json::json!({ "from": part("from"), "to": part("to") })
}

fn string_list(v: &Value) -> Value {
    let items = match v {
        Value::Array(a) => a.clone(),
        Value::Object(o) => o.values().cloned().collect(),
        _ => vec![],
    };
    Value::Array(
        items
            .iter()
            .filter_map(php_string)
            .map(|s| s.trim().to_string())
            .filter(|s| !s.is_empty())
            .map(Value::String)
            .collect(),
    )
}

fn keyvalue(v: &Value) -> Value {
    let mut out = Map::new();
    if let Value::Object(o) = v {
        for (k, val) in o {
            if let Some(s) = php_string(val) {
                out.insert(k.clone(), Value::String(s));
            }
        }
    }
    Value::Object(out)
}

fn rows(children: &[FieldBuilder], v: &Value, ctx: &ResolveContext) -> Vec<Value> {
    let items: Vec<&Value> = match v {
        Value::Array(a) => a.iter().collect(),
        Value::Object(o) => o.values().collect(),
        _ => vec![],
    };
    items
        .into_iter()
        .filter_map(Value::as_object)
        .map(|row| resolve(children, row, ctx))
        .filter(|row| !row.values().all(is_empty))
        .map(Value::Object)
        .collect()
}

/// A value a blank repeater row holds; a daterange resolves to all-null keys, not null.
fn is_empty(v: &Value) -> bool {
    match v {
        Value::Null | Value::Bool(false) => true,
        Value::Array(a) => a.is_empty(),
        Value::Object(o) => o.is_empty() || o.values().all(Value::is_null),
        _ => false,
    }
}
