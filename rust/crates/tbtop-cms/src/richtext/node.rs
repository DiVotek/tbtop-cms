//! One Lexical node → HTML.

use serde_json::Value;

pub(super) const MAX_DEPTH: usize = 64;
pub(super) const MAX_NODES: usize = 10_000;

/// Text format bits and their tags, innermost first.
const FORMATS: [(i64, &str); 7] =
    [(1, "strong"), (2, "em"), (16, "code"), (8, "u"), (4, "s"), (32, "sub"), (64, "sup")];

#[derive(Default)]
pub(super) struct Renderer {
    nodes: usize,
}

impl Renderer {
    pub fn children(&mut self, node: &Value, depth: usize) -> String {
        if depth >= MAX_DEPTH {
            return String::new();
        }
        let mut html = String::new();
        for child in node["children"].as_array().into_iter().flatten().filter(|c| c.is_object()) {
            if self.nodes >= MAX_NODES {
                break;
            }
            self.nodes += 1;
            html.push_str(&self.node(child, depth + 1));
        }
        html
    }

    fn node(&mut self, node: &Value, depth: usize) -> String {
        match node["type"].as_str().unwrap_or_default() {
            "paragraph" => self.block("p", node, depth),
            "heading" => {
                let tag = node["tag"].as_str().filter(|t| matches!(*t, "h1" | "h2" | "h3" | "h4" | "h5" | "h6"));
                self.block(tag.unwrap_or("p"), node, depth)
            }
            "quote" => self.block("blockquote", node, depth),
            "list" => self.list(node, depth),
            "listitem" => self.block("li", node, depth),
            "code" => format!("<pre><code>{}</code></pre>", self.children(node, depth)),
            "linebreak" => "<br>".into(),
            "text" => text(node),
            "link" | "autolink" => {
                let inner = self.children(node, depth);
                link(node, inner)
            }
            _ => self.children(node, depth),
        }
    }

    fn block(&mut self, tag: &str, node: &Value, depth: usize) -> String {
        let align = match node["format"].as_str() {
            Some(a @ ("center" | "right" | "justify")) => format!(" style=\"text-align:{a}\""),
            _ => String::new(),
        };
        format!("<{tag}{align}>{}</{tag}>", self.children(node, depth))
    }

    fn list(&mut self, node: &Value, depth: usize) -> String {
        let ordered = node["listType"].as_str() == Some("number");
        let tag = if ordered { "ol" } else { "ul" };
        let start =
            node["start"].as_i64().filter(|s| ordered && *s > 1).map(|s| format!(" start=\"{s}\"")).unwrap_or_default();
        format!("<{tag}{start}>{}</{tag}>", self.children(node, depth))
    }
}

fn text(node: &Value) -> String {
    let format = node["format"].as_i64().unwrap_or(0);
    FORMATS
        .iter()
        .filter(|(bit, _)| format & bit != 0)
        .fold(escape(node["text"].as_str().unwrap_or_default()), |html, (_, tag)| format!("<{tag}>{html}</{tag}>"))
}

fn link(node: &Value, children: String) -> String {
    let url = node["url"].as_str().unwrap_or_default();
    if !allowed_url(url) {
        return children;
    }
    let mut attrs = format!("href=\"{}\"", escape(url));
    if let Some(title) = node["title"].as_str().filter(|t| !t.is_empty()) {
        attrs.push_str(&format!(" title=\"{}\"", escape(title)));
    }
    if let Some(target @ ("_blank" | "_self")) = node["target"].as_str() {
        attrs.push_str(&format!(" target=\"{target}\""));
        if target == "_blank" {
            attrs.push_str(" rel=\"noopener noreferrer\"");
        }
    }
    format!("<a {attrs}>{children}</a>")
}

/// Relative URLs, and http(s)/mailto/tel.
pub(crate) fn allowed_url(url: &str) -> bool {
    let url: String = url.chars().filter(|c| !matches!(c, '\t' | '\r' | '\n')).collect();
    let url = url.trim_matches(|c: char| c <= ' ');
    let Some(first) = url.chars().next() else { return false };
    if matches!(first, '/' | '#' | '?') {
        return true;
    }
    let Some((scheme, _)) = url.split_once(':') else { return true };
    let is_scheme = scheme.starts_with(|c: char| c.is_ascii_alphabetic())
        && scheme.chars().all(|c| c.is_ascii_alphanumeric() || matches!(c, '+' | '.' | '-'));
    !is_scheme || matches!(scheme.to_ascii_lowercase().as_str(), "http" | "https" | "mailto" | "tel")
}

/// PHP `htmlspecialchars(.., ENT_QUOTES)`.
pub(crate) fn escape(text: &str) -> String {
    let mut out = String::with_capacity(text.len());
    for c in text.chars() {
        match c {
            '&' => out.push_str("&amp;"),
            '<' => out.push_str("&lt;"),
            '>' => out.push_str("&gt;"),
            '"' => out.push_str("&quot;"),
            '\'' => out.push_str("&#039;"),
            _ => out.push(c),
        }
    }
    out
}
