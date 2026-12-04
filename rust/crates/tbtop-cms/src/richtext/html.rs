//! A small HTML fragment parser: enough of the HTML5 tree rules for the body markup the
//! editor and the API write (blocks, lists, inline formats, links). Comments and doctypes
//! are dropped; head elements before any content are set aside as PHP's DOM parser does.

/// A parsed node: text with its entities decoded, or an element with lowercase names.
#[derive(Clone, Debug, PartialEq, Eq)]
pub(crate) enum Html {
    Text(String),
    Element { tag: String, attrs: Vec<(String, String)>, children: Vec<Html> },
}

/// A parsed fragment: the body's nodes, and whether head elements (`<title>`, `<meta>`,
/// `<style>`, …) came before them.
#[derive(Debug, Default)]
pub(crate) struct Fragment {
    pub body: Vec<Html>,
    pub has_head: bool,
}

const VOID: [&str; 14] =
    ["br", "hr", "img", "input", "meta", "link", "base", "wbr", "area", "col", "embed", "source", "track", "param"];
const RAW_TEXT: [&str; 5] = ["script", "style", "textarea", "title", "xmp"];
const HEAD: [&str; 8] = ["title", "meta", "style", "link", "base", "script", "noscript", "template"];
/// Start tags that close an open `<p>`.
const CLOSES_P: [&str; 21] = [
    "p",
    "h1",
    "h2",
    "h3",
    "h4",
    "h5",
    "h6",
    "ul",
    "ol",
    "blockquote",
    "div",
    "pre",
    "table",
    "section",
    "article",
    "header",
    "footer",
    "nav",
    "aside",
    "figure",
    "hr",
];

enum Token {
    Text(String),
    Start { tag: String, attrs: Vec<(String, String)> },
    End(String),
}

pub(crate) fn parse(html: &str) -> Fragment {
    let mut builder = Builder::default();
    for token in tokens(html) {
        builder.push(token);
    }
    builder.finish()
}

/// An open element: its tag, attributes and the children read so far.
type Open = (String, Vec<(String, String)>, Vec<Html>);

#[derive(Default)]
struct Builder {
    /// The open elements: (tag, attrs, children); index 0 is the body.
    stack: Vec<Open>,
    has_head: bool,
    started: bool,
    /// A head element being skipped, up to its end tag.
    skipping: Option<String>,
}

impl Builder {
    fn push(&mut self, token: Token) {
        if self.stack.is_empty() {
            self.stack.push((String::new(), Vec::new(), Vec::new()));
        }
        if let Some(open) = &self.skipping {
            if matches!(&token, Token::End(tag) if tag == open) {
                self.skipping = None;
            }
            return;
        }
        match token {
            Token::Text(text) => {
                if !self.started && text.trim().is_empty() {
                    return;
                }
                self.started = true;
                let children = &mut self.stack.last_mut().expect("body").2;
                if let Some(Html::Text(last)) = children.last_mut() {
                    last.push_str(&text);
                } else {
                    children.push(Html::Text(text));
                }
            }
            Token::Start { tag, attrs } => {
                if !self.started && HEAD.contains(&tag.as_str()) {
                    self.has_head = true;
                    if !VOID.contains(&tag.as_str()) {
                        self.skipping = Some(tag);
                    }
                    return;
                }
                self.started = true;
                if CLOSES_P.contains(&tag.as_str()) {
                    self.close_within("p", &[]);
                }
                if tag == "li" {
                    self.close_within("li", &["ul", "ol"]);
                }
                if VOID.contains(&tag.as_str()) {
                    self.stack.last_mut().expect("body").2.push(Html::Element { tag, attrs, children: Vec::new() });
                } else {
                    self.stack.push((tag, attrs, Vec::new()));
                }
            }
            Token::End(tag) => {
                if tag == "br" {
                    self.stack.last_mut().expect("body").2.push(Html::Element {
                        tag,
                        attrs: Vec::new(),
                        children: Vec::new(),
                    });
                    return;
                }
                if let Some(at) = self.stack.iter().skip(1).rposition(|(open, ..)| *open == tag) {
                    self.close_to(at + 1);
                }
            }
        }
    }

    /// Closes the innermost open `tag` unless one of `scope` is opened after it.
    fn close_within(&mut self, tag: &str, scope: &[&str]) {
        for at in (1..self.stack.len()).rev() {
            let open = self.stack[at].0.as_str();
            if open == tag {
                self.close_to(at);
                return;
            }
            if scope.contains(&open) {
                return;
            }
        }
    }

    /// Closes the element at `at` and everything opened inside it.
    fn close_to(&mut self, at: usize) {
        while self.stack.len() > at {
            let (tag, attrs, children) = self.stack.pop().expect("open element");
            self.stack.last_mut().expect("body").2.push(Html::Element { tag, attrs, children });
        }
    }

    fn finish(mut self) -> Fragment {
        self.close_to(1);
        let body = self.stack.pop().map(|(.., children)| children).unwrap_or_default();
        Fragment { body, has_head: self.has_head }
    }
}

fn tokens(html: &str) -> Vec<Token> {
    let mut out = Vec::new();
    let mut rest = html;
    while !rest.is_empty() {
        let Some(at) = rest.find('<') else {
            out.push(Token::Text(decode(rest)));
            break;
        };
        if at > 0 {
            out.push(Token::Text(decode(&rest[..at])));
            rest = &rest[at..];
        }
        if let Some(after) = rest.strip_prefix("<!--") {
            rest = after.find("-->").map_or("", |end| &after[end + 3..]);
            continue;
        }
        if rest.starts_with("<!") || rest.starts_with("<?") {
            rest = rest.find('>').map_or("", |end| &rest[end + 1..]);
            continue;
        }
        let closing = rest.starts_with("</");
        let name_at = if closing { 2 } else { 1 };
        let name: String = rest[name_at..].chars().take_while(|c| c.is_ascii_alphanumeric()).collect();
        if !name.starts_with(|c: char| c.is_ascii_alphabetic()) {
            out.push(Token::Text("<".into()));
            rest = &rest[1..];
            continue;
        }
        let tag = name.to_ascii_lowercase();
        let (attrs, after) = attributes(&rest[name_at + name.len()..]);
        rest = after;
        if closing {
            out.push(Token::End(tag));
            continue;
        }
        if RAW_TEXT.contains(&tag.as_str()) {
            let lower = rest.to_ascii_lowercase();
            let end = lower.find(&format!("</{tag}")).unwrap_or(rest.len());
            let text = &rest[..end];
            rest = rest[end..].find('>').map_or("", |close| &rest[end + close + 1..]);
            out.push(Token::Start { tag: tag.clone(), attrs });
            if !text.is_empty() {
                out.push(Token::Text(if tag == "textarea" || tag == "title" { decode(text) } else { text.into() }));
            }
            out.push(Token::End(tag));
            continue;
        }
        out.push(Token::Start { tag, attrs });
    }
    out
}

/// The attributes up to the tag's `>`, and the input after it.
fn attributes(mut rest: &str) -> (Vec<(String, String)>, &str) {
    let mut attrs = Vec::new();
    loop {
        rest = rest.trim_start_matches(|c: char| c.is_whitespace() || c == '/');
        if rest.is_empty() {
            return (attrs, rest);
        }
        if let Some(after) = rest.strip_prefix('>') {
            return (attrs, after);
        }
        let name_len = rest.find(|c: char| c.is_whitespace() || matches!(c, '=' | '>' | '/')).unwrap_or(rest.len());
        let name = rest[..name_len.max(1)].to_ascii_lowercase();
        rest = rest[name_len.max(1)..].trim_start();
        let mut value = String::new();
        if let Some(after) = rest.strip_prefix('=') {
            let after = after.trim_start();
            if let Some(quote) = after.chars().next().filter(|c| matches!(c, '"' | '\'')) {
                let body = &after[1..];
                let end = body.find(quote).unwrap_or(body.len());
                value = decode(&body[..end]);
                rest = body.get(end + 1..).unwrap_or("");
            } else {
                let end = after.find(|c: char| c.is_whitespace() || c == '>').unwrap_or(after.len());
                value = decode(&after[..end]);
                rest = &after[end..];
            }
        }
        if !attrs.iter().any(|(n, _)| *n == name) {
            attrs.push((name, value));
        }
    }
}

/// Decodes the character references text uses: the XML five, `&nbsp;` and numeric ones.
fn decode(text: &str) -> String {
    if !text.contains('&') {
        return text.to_string();
    }
    let mut out = String::with_capacity(text.len());
    let mut rest = text;
    while let Some(at) = rest.find('&') {
        out.push_str(&rest[..at]);
        rest = &rest[at..];
        let end = rest.find(';').filter(|end| *end <= 10);
        let decoded = end.and_then(|end| entity(&rest[1..end]).map(|c| (c, end)));
        match decoded {
            Some((c, end)) => {
                out.push(c);
                rest = &rest[end + 1..];
            }
            None => {
                out.push('&');
                rest = &rest[1..];
            }
        }
    }
    out.push_str(rest);
    out
}

fn entity(name: &str) -> Option<char> {
    if let Some(number) = name.strip_prefix('#') {
        let code = match number.strip_prefix(['x', 'X']) {
            Some(hex) => u32::from_str_radix(hex, 16).ok()?,
            None => number.parse().ok()?,
        };
        return char::from_u32(code);
    }
    Some(match name {
        "amp" => '&',
        "lt" => '<',
        "gt" => '>',
        "quot" => '"',
        "apos" => '\'',
        "nbsp" => '\u{a0}',
        _ => return None,
    })
}

#[cfg(test)]
mod tests {
    use super::*;

    fn el(tag: &str, children: Vec<Html>) -> Html {
        Html::Element { tag: tag.into(), attrs: Vec::new(), children }
    }

    fn text(t: &str) -> Html {
        Html::Text(t.into())
    }

    #[test]
    fn nests_blocks_and_closes_implied_ends() {
        let fragment = parse("<p>One <strong>two</strong><p>Three<ul><li>a<li>b &amp; c</ul>");
        assert_eq!(
            fragment.body,
            vec![
                el("p", vec![text("One "), el("strong", vec![text("two")])]),
                el("p", vec![text("Three")]),
                el("ul", vec![el("li", vec![text("a")]), el("li", vec![text("b & c")])]),
            ]
        );
        assert!(!fragment.has_head);
    }

    #[test]
    fn reads_attributes_and_sets_head_elements_aside() {
        let fragment = parse("<title>x</title><a HREF='/a?b=1&amp;c=2' target=_blank>go</a>");
        assert!(fragment.has_head);
        assert_eq!(
            fragment.body,
            vec![Html::Element {
                tag: "a".into(),
                attrs: vec![("href".into(), "/a?b=1&c=2".into()), ("target".into(), "_blank".into())],
                children: vec![text("go")],
            }]
        );
    }
}
