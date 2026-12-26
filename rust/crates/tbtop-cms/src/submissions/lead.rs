//! Who sent a submission, from its payload. PHP `LeadIdentity`.

use serde_json::{Map, Value};

fn text(value: Option<&Value>) -> Option<String> {
    match value? {
        Value::String(s) if !s.trim().is_empty() => Some(s.trim().to_string()),
        Value::Number(n) => Some(n.to_string()),
        Value::Bool(true) => Some("1".into()),
        _ => None,
    }
}

/// The `name` field.
pub fn lead_name(payload: &Map<String, Value>) -> Option<String> {
    text(payload.get("name"))
}

/// How to reach the lead: the email, else a phone a custom form collects.
pub fn lead_contact(payload: &Map<String, Value>) -> Option<String> {
    text(payload.get("email")).or_else(|| text(payload.get("phone")))
}

/// Who sent it: `name · email`, either one, or the first value (cut to 60 characters).
pub fn lead_label(payload: &Map<String, Value>) -> Option<String> {
    match (text(payload.get("name")), text(payload.get("email"))) {
        (Some(name), Some(email)) => Some(format!("{name} · {email}")),
        (Some(one), None) | (None, Some(one)) => Some(one),
        (None, None) => payload.values().find_map(|v| text(Some(v))).map(|first| {
            if first.chars().count() > 60 {
                format!("{}…", first.chars().take(59).collect::<String>())
            } else {
                first
            }
        }),
    }
}
