//! HTML → Lexical nodes, as the admin editor reads pasted HTML. A port of PHP
//! `RichtextHtmlToNodes`: no markup passes through, only a link's `href` is kept.

use serde_json::{Value, json};

use super::html::{self, Html};
use super::node::{MAX_DEPTH, MAX_NODES};

const DROPPED: [&str; 16] = [
    "script", "style", "template", "iframe", "noscript", "object", "embed", "svg", "math", "head", "title", "textarea",
    "select", "canvas", "frame", "frameset",
];

/// Block containers with no node of their own: their inline content becomes paragraphs.
const CONTAINERS: [&str; 23] = [
    "div",
    "section",
    "article",
    "header",
    "footer",
    "main",
    "aside",
    "nav",
    "figure",
    "figcaption",
    "address",
    "details",
    "summary",
    "form",
    "fieldset",
    "table",
    "caption",
    "tr",
    "td",
    "th",
    "dl",
    "dt",
    "dd",
];

const BLOCKS: [&str; 6] = ["paragraph", "heading", "quote", "list", "listitem", "code"];

fn format_bit(tag: &str) -> Option<i64> {
    Some(match tag {
        "strong" | "b" => 1,
        "em" | "i" => 2,
        "s" => 4,
        "u" => 8,
        "code" => 16,
        _ => return None,
    })
}

/// The editor state (`{root: {children}}`) of an HTML fragment.
pub fn from_html(source: &str) -> Value {
    let fragment = html::parse(source);
    let mut converter = Converter::default();
    let children = converter.children(&fragment.body, 0, 0);
    json!({ "root": { "children": wrap_inline(children, "paragraph") } })
}

#[derive(Default)]
struct Converter {
    nodes: usize,
}

impl Converter {
    /// `depth` counts output nesting (blocks, links) only.
    fn children(&mut self, nodes: &[Html], format: i64, depth: usize) -> Vec<Value> {
        if depth >= MAX_DEPTH {
            return Vec::new();
        }
        let mut out = Vec::new();
        for node in nodes {
            if self.nodes >= MAX_NODES {
                break;
            }
            self.nodes += 1;
            out.extend(self.node(node, format, depth));
        }
        out
    }

    fn node(&mut self, node: &Html, format: i64, depth: usize) -> Vec<Value> {
        let (tag, attrs, children) = match node {
            Html::Text(text) if text.is_empty() => return Vec::new(),
            Html::Text(text) => return vec![json!({ "type": "text", "text": text, "format": format })],
            Html::Element { tag, attrs, children } => (tag.as_str(), attrs, children),
        };
        if DROPPED.contains(&tag) {
            return Vec::new();
        }
        if let Some(bit) = format_bit(tag) {
            return self.children(children, format | bit, depth);
        }
        match tag {
            "p" => vec![self.block("paragraph", children, format, depth)],
            "h1" | "h2" | "h3" | "h4" | "h5" | "h6" => {
                let mut heading = self.block("heading", children, format, depth);
                let mut tagged = serde_json::Map::new();
                tagged.insert("tag".into(), json!(tag));
                tagged.extend(heading.as_object_mut().map(std::mem::take).unwrap_or_default());
                vec![Value::Object(tagged)]
            }
            "blockquote" => vec![self.block("quote", children, format, depth)],
            "ul" | "ol" => {
                let items = self.children(children, format, depth + 1);
                vec![json!({
                    "type": "list",
                    "listType": if tag == "ol" { "number" } else { "bullet" },
                    "children": wrap_inline(items, "listitem"),
                })]
            }
            "li" => vec![self.block("listitem", children, format, depth)],
            "pre" => vec![json!({
                "type": "code",
                "children": [{ "type": "text", "text": text_content(children), "format": 0 }],
            })],
            "br" => vec![json!({ "type": "linebreak" })],
            "a" => {
                let inner = self.children(children, format, depth + 1);
                let href = attrs.iter().find(|(name, _)| name == "href").map(|(_, v)| v.as_str()).unwrap_or("");
                if href.is_empty() {
                    inner
                } else if inner.iter().any(is_block) {
                    link_around(inner, href)
                } else {
                    vec![json!({ "type": "link", "url": href, "children": inner })]
                }
            }
            _ if CONTAINERS.contains(&tag) => wrap_inline(self.children(children, format, depth), "paragraph"),
            _ => self.children(children, format, depth),
        }
    }

    fn block(&mut self, kind: &str, children: &[Html], format: i64, depth: usize) -> Value {
        json!({ "type": kind, "children": self.children(children, format, depth + 1) })
    }
}

fn text_content(nodes: &[Html]) -> String {
    nodes
        .iter()
        .map(|node| match node {
            Html::Text(text) => text.clone(),
            Html::Element { children, .. } => text_content(children),
        })
        .collect()
}

fn is_block(node: &Value) -> bool {
    node["type"].as_str().is_some_and(|t| BLOCKS.contains(&t))
}

/// A block inside a link: the block is hoisted out and the link moves inside it.
fn link_around(nodes: Vec<Value>, href: &str) -> Vec<Value> {
    group_runs(
        nodes,
        &|run| json!({ "type": "link", "url": href, "children": run }),
        Some(&|mut block: Value| {
            let children = block["children"].as_array().cloned().unwrap_or_default();
            block["children"] = Value::Array(link_around(children, href));
            block
        }),
    )
}

/// Wraps each run of loose inline nodes in a `wrapper` node; whitespace-only runs are dropped.
fn wrap_inline(nodes: Vec<Value>, wrapper: &str) -> Vec<Value> {
    group_runs(nodes, &|run| json!({ "type": wrapper, "children": run }), None)
}

fn group_runs(
    nodes: Vec<Value>,
    wrap_run: &dyn Fn(Vec<Value>) -> Value,
    map_block: Option<&dyn Fn(Value) -> Value>,
) -> Vec<Value> {
    let mut out = Vec::new();
    let mut run = Vec::new();
    let flush = |run: &mut Vec<Value>, out: &mut Vec<Value>| {
        if !is_blank(run) {
            out.push(wrap_run(std::mem::take(run)));
        }
        run.clear();
    };
    for node in nodes {
        if !is_block(&node) {
            run.push(node);
            continue;
        }
        flush(&mut run, &mut out);
        out.push(map_block.map_or_else(|| node.clone(), |map| map(node.clone())));
    }
    flush(&mut run, &mut out);
    out
}

fn is_blank(run: &[Value]) -> bool {
    run.iter().all(|node| node["type"] == "text" && node["text"].as_str().is_some_and(|t| t.trim().is_empty()))
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn converts_blocks_formats_and_links() {
        let state = from_html("<h2>Title</h2>\n<p>It <strong>began</strong> <a href=\"/x\">here</a>.</p>");
        assert_eq!(
            state,
            json!({ "root": { "children": [
                { "tag": "h2", "type": "heading", "children": [{ "type": "text", "text": "Title", "format": 0 }] },
                { "type": "paragraph", "children": [
                    { "type": "text", "text": "It ", "format": 0 },
                    { "type": "text", "text": "began", "format": 1 },
                    { "type": "text", "text": " ", "format": 0 },
                    { "type": "link", "url": "/x", "children": [{ "type": "text", "text": "here", "format": 0 }] },
                    { "type": "text", "text": ".", "format": 0 },
                ] },
            ] } })
        );
        assert_eq!(
            super::super::to_html(&state),
            "<h2>Title</h2><p>It <strong>began</strong> <a href=\"/x\">here</a>.</p>"
        );
    }

    #[test]
    fn loose_text_becomes_a_paragraph() {
        assert_eq!(
            from_html("Plain <em>text</em>"),
            json!({ "root": { "children": [{ "type": "paragraph", "children": [
                { "type": "text", "text": "Plain ", "format": 0 },
                { "type": "text", "text": "text", "format": 2 },
            ] }] } })
        );
    }
}
