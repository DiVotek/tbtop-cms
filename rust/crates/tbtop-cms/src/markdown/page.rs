//! A page's markdown twin. A port of PHP `PageMarkdown` and `BlockMarkdown`.

use serde_json::Value;

use super::MarkdownContext;
use super::text as md;
use crate::blocks::ResolvedBlock;
use crate::forms::translatable_paths;
use crate::locale::is_blank;
use crate::registry::Registries;
use tbtop_admin::dsl::S;

/// What the page's twin is made of besides the context.
pub(crate) struct Twin<'a> {
    pub heading: Option<String>,
    pub summary: Option<String>,
    pub body: Option<&'a Value>,
    pub blocks: &'a [ResolvedBlock],
    pub seo: &'a Value,
    /// The page type's own part (`to_markdown`), already rendered.
    pub type_part: String,
    /// "About {site}" and the intro, already rendered.
    pub about: String,
}

pub(crate) fn render(ctx: &MarkdownContext, twin: Twin<'_>, registries: &Registries) -> String {
    let heading = twin.heading.filter(|h| !h.trim().is_empty());
    let heading = heading.unwrap_or_else(|| twin.seo["ownTitle"].as_str().unwrap_or_default().to_string());
    let mut parts = vec![
        frontmatter(ctx, twin.seo),
        md::heading(1, &heading),
        ctx.text(twin.summary.as_deref()),
        twin.body.map(|b| ctx.richtext(b)).unwrap_or_default(),
    ];
    parts.extend(twin.blocks.iter().map(|block| block_markdown(block, ctx, registries)));
    parts.push(twin.type_part);
    parts.push(twin.about);
    parts.push(json_ld(&twin.seo["jsonLd"]));
    let parts: Vec<String> = parts.into_iter().filter(|p| !p.is_empty()).collect();
    format!("{}\n", parts.join("\n\n"))
}

/// The block's own `to_markdown`, else the text of its translatable fields.
fn block_markdown(block: &ResolvedBlock, ctx: &MarkdownContext, registries: &Registries) -> String {
    let Some(kind) = registries.blocks.get(&block.kind) else { return String::new() };
    let own = kind.to_markdown(&block.props, ctx);
    let markdown = own.unwrap_or_else(|| {
        let paths = translatable_paths(&kind.form(&S::new()));
        fallback(&block.props, &paths, "", ctx)
    });
    markdown.trim().to_string()
}

fn fallback(value: &Value, paths: &[String], path: &str, ctx: &MarkdownContext) -> String {
    match value {
        Value::String(text) if paths.iter().any(|p| p == path) => {
            if crate::richtext::looks_like_html(text) {
                ctx.richtext(value)
            } else {
                ctx.text(Some(text))
            }
        }
        Value::Array(items) => join(items.iter().map(|item| fallback(item, paths, path, ctx))),
        Value::Object(map) => join(map.iter().map(|(key, child)| {
            let child_path = if path.is_empty() { key.clone() } else { format!("{path}.{key}") };
            fallback(child, paths, &child_path, ctx)
        })),
        _ => String::new(),
    }
}

fn join(parts: impl Iterator<Item = String>) -> String {
    parts.filter(|p| !p.is_empty()).collect::<Vec<_>>().join("\n\n")
}

fn frontmatter(ctx: &MarkdownContext, seo: &Value) -> String {
    let mut lines = vec!["---".to_string()];
    let fields = [
        ("title", seo["title"].as_str().unwrap_or_default()),
        ("description", seo["description"].as_str().unwrap_or_default()),
        ("url", ctx.url.as_str()),
        ("lang", ctx.locale()),
        ("image", seo["ogImage"].as_str().unwrap_or_default()),
    ];
    lines.extend(fields.iter().filter(|(_, v)| !v.is_empty()).map(|(k, v)| format!("{k}: {}", yaml(v))));
    let alternates: Vec<&Value> =
        seo["alternates"].as_array().into_iter().flatten().filter(|row| row["locale"] != ctx.locale()).collect();
    if !alternates.is_empty() {
        lines.push("alternates:".into());
        for row in alternates {
            let (locale, url) = (row["locale"].as_str().unwrap_or_default(), row["url"].as_str().unwrap_or_default());
            lines.push(format!("  {}: {}", yaml(locale), yaml(url)));
        }
    }
    lines.push("---".into());
    lines.join("\n")
}

/// A JSON string: YAML reads it as a quoted scalar.
fn yaml(value: &str) -> String {
    Value::String(value.to_string()).to_string()
}

fn json_ld(nodes: &Value) -> String {
    match nodes.as_array() {
        Some(list) if !list.is_empty() && !is_blank(nodes) => md::fence(&pretty(nodes), "json"),
        _ => String::new(),
    }
}

/// PHP's `JSON_PRETTY_PRINT`: four-space indent.
fn pretty(value: &Value) -> String {
    let mut out = Vec::new();
    let formatter = serde_json::ser::PrettyFormatter::with_indent(b"    ");
    let mut serializer = serde_json::Serializer::with_formatter(&mut out, formatter);
    serde::Serialize::serialize(value, &mut serializer).expect("JSON serialization is infallible");
    String::from_utf8(out).expect("serde_json writes UTF-8")
}
