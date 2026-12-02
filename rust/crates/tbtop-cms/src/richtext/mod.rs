//! Lexical editor state → HTML for the site. A port of PHP `RichtextHtmlRenderer`:
//! paragraphs, headings, quotes, lists, code, line breaks, formatted text and links with a
//! safe scheme; alignment as `text-align`. At most 64 levels and 10 000 nodes.
//!
//! Not ported: HTML strings (legacy values) converted to nodes; one renders as `""`.

mod node;

use serde_json::Value;
use tbtop_admin::dsl::FieldBuilder;

use crate::blocks::ResolveContext;
use crate::forms::FieldResolver;
use crate::locale::is_blank;

/// The wire kind of a richtext field.
pub const KIND: &str = "richtext";

/// Whether a link may point here: relative URLs, and http(s)/mailto/tel.
pub fn is_safe_url(url: &str) -> bool {
    node::allowed_url(url)
}

/// The HTML of a stored richtext value: an editor state (`{root}`), its JSON text or plain
/// text (one paragraph); `""` for anything else.
pub fn to_html(value: &Value) -> String {
    root(value).map(|root| node::Renderer::default().children(&root, 0)).unwrap_or_default()
}

fn root(value: &Value) -> Option<Value> {
    match value {
        Value::Object(state) => state.get("root").cloned(),
        Value::String(text) => {
            if let Ok(Value::Object(state)) = serde_json::from_str::<Value>(text) {
                return state.get("root").cloned();
            }
            if text.trim().is_empty() {
                return None;
            }
            if looks_like_html(text) {
                tracing::warn!("richtext: HTML values are not converted in the spike");
                return None;
            }
            let paragraph =
                serde_json::json!({ "type": "paragraph", "children": [{ "type": "text", "text": text, "format": 0 }] });
            Some(serde_json::json!({ "children": [paragraph] }))
        }
        _ => None,
    }
}

/// `<tag` at the start, as PHP `RichtextState::isHtml`.
fn looks_like_html(text: &str) -> bool {
    let rest = text.trim_start().strip_prefix('<').unwrap_or_default();
    let tag: String = rest.chars().take_while(char::is_ascii_alphanumeric).collect();
    tag.starts_with(|c: char| c.is_ascii_alphabetic())
        && rest[tag.len()..].starts_with(|c: char| c.is_whitespace() || c == '/' || c == '>')
}

/// Resolves `richtext` fields to HTML, null when blank.
pub struct RichtextResolver;

impl FieldResolver for RichtextResolver {
    async fn resolve(&self, value: Value, _field: &FieldBuilder, _ctx: &ResolveContext) -> Value {
        if is_blank(&value) {
            return Value::Null;
        }
        let html = to_html(&value);
        if html.is_empty() { Value::Null } else { Value::String(html) }
    }
}
