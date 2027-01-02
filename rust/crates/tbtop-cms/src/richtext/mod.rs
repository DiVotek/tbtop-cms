//! Lexical editor state → HTML for the site. A port of PHP `RichtextHtmlRenderer`:
//! paragraphs, headings, quotes, lists, code, line breaks, formatted text and links with a
//! safe scheme; alignment as `text-align`. At most 64 levels and 10 000 nodes.
//! An HTML string (a legacy value, or what the API takes) is converted to nodes first
//! ([`from_html`]).

mod from_html;
pub(crate) mod html;
mod markdown;
mod node;
pub use from_html::from_html;
pub(crate) use node::escape;

use serde_json::Value;
use tbtop_admin::dsl::{FieldBuilder, S};

use crate::blocks::{ResolveContext, ResolveError};
use crate::forms::FieldType;

/// Whether a link may point here: relative URLs, and http(s)/mailto/tel.
pub fn is_safe_url(url: &str) -> bool {
    node::allowed_url(url)
}

/// The markdown of a stored richtext value; `""` when there is nothing to render.
pub fn to_markdown(value: &Value) -> String {
    root(value).map(|root| markdown::Markdown::default().blocks(&root, 0).trim().to_string()).unwrap_or_default()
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
                return from_html(text).get("root").cloned();
            }
            let paragraph =
                serde_json::json!({ "type": "paragraph", "children": [{ "type": "text", "text": text, "format": 0 }] });
            Some(serde_json::json!({ "children": [paragraph] }))
        }
        _ => None,
    }
}

/// `<tag` at the start, as PHP `RichtextState::isHtml`.
pub(crate) fn looks_like_html(text: &str) -> bool {
    let rest = text.trim_start().strip_prefix('<').unwrap_or_default();
    let tag: String = rest.chars().take_while(char::is_ascii_alphanumeric).collect();
    tag.starts_with(|c: char| c.is_ascii_alphabetic())
        && rest[tag.len()..].starts_with(|c: char| c.is_whitespace() || c == '/' || c == '>')
}

/// The `richtext` field type: HTML, null when blank. The stored value stays JSON: an
/// editor state, its JSON text or plain text.
#[derive(Default)]
pub struct Richtext;

impl FieldType for Richtext {
    const KIND: &'static str = "richtext";
    type Stored = Value;
    type Prop = Option<String>;

    fn field(s: &S, name: &str) -> FieldBuilder {
        s.richtext(name).into()
    }

    async fn resolve(
        &self,
        value: Option<Value>,
        _field: &FieldBuilder,
        _ctx: &ResolveContext,
    ) -> Result<Option<String>, ResolveError> {
        Ok(value.map(|v| to_html(&v)).filter(|html| !html.is_empty()))
    }
}
