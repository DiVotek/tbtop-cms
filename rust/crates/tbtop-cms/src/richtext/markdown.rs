//! Lexical nodes → markdown, for a page's markdown twin. A port of PHP
//! `RichtextMarkdownRenderer`.

use serde_json::Value;

use super::node::{MAX_DEPTH, MAX_NODES, allowed_url};
use crate::markdown::text as md;

/// Format bits and their markers; code (16) wraps alone.
const FORMATS: [(i64, &str); 3] = [(1, "**"), (2, "_"), (4, "~~")];
const CODE: i64 = 16;

#[derive(Default)]
pub(super) struct Markdown {
    nodes: usize,
}

impl Markdown {
    pub fn blocks(&mut self, node: &Value, depth: usize) -> String {
        let parts: Vec<String> = self
            .children(node, depth)
            .iter()
            .map(|child| self.block(child, depth + 1))
            .filter(|part| !part.trim().is_empty())
            .collect();
        parts.join("\n\n")
    }

    fn block(&mut self, node: &Value, depth: usize) -> String {
        match node["type"].as_str() {
            Some("paragraph") => md::escape_line_start(&self.inline(node, depth)),
            Some("heading") => self.heading(node, depth),
            Some("quote") => quote(&self.inline(node, depth)),
            Some("list") => self.list(node, depth, 0),
            Some("code") => self.code(node, depth),
            _ => self.node(node, depth),
        }
    }

    /// The page heading is the only H1, so `h1` becomes `##`.
    fn heading(&mut self, node: &Value, depth: usize) -> String {
        let level = node["tag"]
            .as_str()
            .and_then(|tag| tag.strip_prefix('h'))
            .and_then(|n| n.parse::<usize>().ok())
            .filter(|n| (1..=6).contains(n))
            .map(|n| n.max(2));
        let text = md::inline(&self.inline(node, depth));
        match (text.is_empty(), level) {
            (true, _) => String::new(),
            (false, None) => md::escape_line_start(&text),
            (false, Some(level)) => format!("{} {text}", "#".repeat(level)),
        }
    }

    fn list(&mut self, node: &Value, depth: usize, indent: usize) -> String {
        let ordered = node["listType"] == "number";
        let mut number = node["start"].as_i64().filter(|n| *n > 0).unwrap_or(1);
        let pad = " ".repeat(indent);
        let mut lines = Vec::new();
        for item in self.children(node, depth) {
            let (text, nested) = self.list_item(&item, depth + 1, indent + if ordered { 3 } else { 2 });
            if !text.is_empty() {
                let marker = if ordered { format!("{number}. ") } else { "- ".to_string() };
                number += i64::from(ordered);
                lines.push(format!("{pad}{marker}{text}"));
            }
            lines.extend(nested);
        }
        lines.join("\n")
    }

    fn list_item(&mut self, item: &Value, depth: usize, indent: usize) -> (String, Vec<String>) {
        let mut text = String::new();
        let mut nested = Vec::new();
        for child in self.children(item, depth) {
            if child["type"] == "list" {
                let list = self.list(&child, depth + 1, indent);
                nested.extend(list.split('\n').filter(|l| !l.trim().is_empty()).map(str::to_string));
                continue;
            }
            text.push_str(&self.node(&child, depth + 1));
        }
        (md::escape_line_start(&md::inline(&text)), nested)
    }

    fn code(&mut self, node: &Value, depth: usize) -> String {
        let text: String = self
            .children(node, depth)
            .iter()
            .map(|c| if c["type"] == "linebreak" { "\n" } else { c["text"].as_str().unwrap_or_default() })
            .collect();
        md::fence(&text, "")
    }

    fn inline(&mut self, node: &Value, depth: usize) -> String {
        self.children(node, depth).iter().map(|child| self.node(child, depth + 1)).collect()
    }

    fn node(&mut self, node: &Value, depth: usize) -> String {
        match node["type"].as_str() {
            Some("text") => text(node),
            Some("linebreak") => "  \n".into(),
            Some("link" | "autolink") => {
                let inner = self.inline(node, depth);
                link(node, inner)
            }
            _ => self.inline(node, depth),
        }
    }

    fn children(&mut self, node: &Value, depth: usize) -> Vec<Value> {
        if depth >= MAX_DEPTH {
            return Vec::new();
        }
        let mut out = Vec::new();
        for child in node["children"].as_array().into_iter().flatten().filter(|c| c.is_object()) {
            if self.nodes >= MAX_NODES {
                break;
            }
            self.nodes += 1;
            out.push(child.clone());
        }
        out
    }
}

/// Markers hug the words: `** bold **` is not bold in markdown.
fn text(node: &Value) -> String {
    let text = node["text"].as_str().unwrap_or_default();
    let format = node["format"].as_i64().unwrap_or(0);
    if text.trim().is_empty() {
        return text.to_string();
    }
    if format & CODE != 0 {
        return code_span(text);
    }
    let inner = text.trim();
    let lead = &text[..text.len() - text.trim_start().len()];
    let trail = &text[text.trim_end().len()..];
    let mut inner = md::escape(inner);
    for (bit, marker) in FORMATS {
        if format & bit != 0 {
            inner = format!("{marker}{inner}{marker}");
        }
    }
    format!("{lead}{inner}{trail}")
}

fn link(node: &Value, text: String) -> String {
    let url = node["url"].as_str().unwrap_or_default().trim();
    if url.is_empty() || !allowed_url(url) || text.trim().is_empty() {
        return text;
    }
    format!("[{text}]({})", md::url(url))
}

fn quote(markdown: &str) -> String {
    let markdown = markdown.trim();
    if markdown.is_empty() {
        return String::new();
    }
    markdown.split('\n').map(|line| format!("> {line}")).collect::<Vec<_>>().join("\n")
}

fn code_span(text: &str) -> String {
    let longest = text.split(|c| c != '`').map(str::len).max().unwrap_or(0);
    let ticks = "`".repeat(longest + 1);
    let pad = if text.starts_with('`') || text.ends_with('`') { " " } else { "" };
    format!("{ticks}{pad}{text}{pad}{ticks}")
}
