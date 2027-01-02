//! Markdown negotiation and richtext → markdown.

use pretty_assertions::assert_eq;
use serde_json::json;
use tbtop_cms::markdown::{accepts, suffix_path};
use tbtop_cms::richtext::to_markdown;

#[test]
fn accept_header_negotiation() {
    assert!(accepts(Some("text/markdown"), false));
    assert!(accepts(Some("text/markdown, text/html"), false));
    assert!(!accepts(Some("text/html, text/markdown"), false));
    assert!(accepts(Some("text/html;q=0.5, text/markdown"), false));
    assert!(!accepts(Some("text/markdown;q=0"), false));
    assert!(!accepts(Some("text/html,application/xhtml+xml,*/*;q=0.8"), false));
    assert!(!accepts(Some("text/markdown"), true), "an Inertia visit gets the page");
    assert!(!accepts(None, false));
}

#[test]
fn suffix_paths() {
    assert_eq!(suffix_path("/blog/first-post.md"), Some("blog/first-post".into()));
    assert_eq!(suffix_path("index.md"), Some(String::new()));
    assert_eq!(suffix_path(".md"), None);
    assert_eq!(suffix_path("blog"), None);
}

#[test]
fn richtext_to_markdown() {
    let state = json!({ "root": { "children": [
        { "type": "heading", "tag": "h1", "children": [{ "type": "text", "text": "Title" }] },
        { "type": "paragraph", "children": [
            { "type": "text", "text": "Hello ", "format": 0 },
            { "type": "text", "text": "bold", "format": 1 },
            { "type": "text", "text": " and ", "format": 0 },
            { "type": "link", "url": "https://acme.test/a b", "children": [{ "type": "text", "text": "a link" }] },
            { "type": "link", "url": "javascript:alert(1)", "children": [{ "type": "text", "text": " no" }] },
        ] },
        { "type": "list", "listType": "number", "children": [
            { "type": "listitem", "children": [{ "type": "text", "text": "one" }] },
            { "type": "listitem", "children": [
                { "type": "text", "text": "two" },
                { "type": "list", "listType": "bullet", "children": [
                    { "type": "listitem", "children": [{ "type": "text", "text": "nested" }] },
                ] },
            ] },
        ] },
        { "type": "quote", "children": [{ "type": "text", "text": "# not a heading" }] },
        { "type": "code", "children": [{ "type": "text", "text": "let a = `b`;" }] },
    ] } });
    let expected = "## Title\n\n\
        Hello **bold** and [a link](https://acme.test/a%20b) no\n\n\
        1. one\n2. two\n   - nested\n\n\
        > # not a heading\n\n\
        ```\nlet a = `b`;\n```";
    assert_eq!(to_markdown(&state), expected);
}
