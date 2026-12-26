//! Markdown text helpers. A port of PHP `Markdown` and `LlmsTxtMarkdown`.

/// Backslash-escapes the characters that would turn text into markup.
pub fn escape(text: &str) -> String {
    let mut out = String::with_capacity(text.len());
    for c in text.chars() {
        if matches!(c, '\\' | '`' | '*' | '_' | '[' | ']' | '<' | '>' | '~' | '|') {
            out.push('\\');
        }
        out.push(c);
    }
    out
}

/// Escapes what reads as a heading, quote, list item or rule at a line start.
pub fn escape_line_start(text: &str) -> String {
    let lines = text.split('\n').map(|line| {
        let body = line.trim_start_matches([' ', '\t']);
        let indent = &line[..line.len() - body.len()];
        if body.starts_with(['#', '>', '+', '-', '=']) {
            return format!("{indent}\\{body}");
        }
        let digits = body.chars().take_while(char::is_ascii_digit).count();
        match body[digits..].chars().next() {
            Some('.' | ')') if digits > 0 => format!("{indent}{}\\{}", &body[..digits], &body[digits..]),
            _ => line.to_string(),
        }
    });
    lines.collect::<Vec<_>>().join("\n")
}

/// Collapses whitespace runs to one space and trims.
pub fn inline(text: &str) -> String {
    text.split_whitespace().collect::<Vec<_>>().join(" ")
}

/// Plain text as paragraphs: lines keep a hard break, everything is escaped.
pub fn text(text: &str) -> String {
    let normalized = text.replace("\r\n", "\n");
    let mut out = Vec::new();
    for paragraph in split_paragraphs(normalized.trim()) {
        let lines: Vec<String> =
            paragraph.trim().split('\n').map(|line| escape(line.trim())).filter(|line| !line.is_empty()).collect();
        let joined = escape_line_start(&lines.join("  \n"));
        if !joined.is_empty() {
            out.push(joined);
        }
    }
    out.join("\n\n")
}

/// Splits on blank lines (a newline, optional whitespace, a newline).
fn split_paragraphs(text: &str) -> Vec<String> {
    let mut paragraphs = vec![String::new()];
    let mut blank_run = false;
    for line in text.split('\n') {
        if line.trim().is_empty() {
            blank_run = true;
            continue;
        }
        let current = paragraphs.last_mut().expect("never empty");
        if blank_run && !current.is_empty() {
            paragraphs.push(line.to_string());
        } else {
            if !current.is_empty() {
                current.push('\n');
            }
            current.push_str(line);
        }
        blank_run = false;
    }
    paragraphs
}

/// `## text`; `""` for blank text.
pub fn heading(level: usize, text: &str) -> String {
    let text = inline(text);
    if text.is_empty() { String::new() } else { format!("{} {}", "#".repeat(level.clamp(1, 6)), escape(&text)) }
}

/// `[text](url)`; an unsafe URL keeps only the text.
pub fn link(text: &str, url: &str) -> String {
    if !crate::richtext::is_safe_url(url) {
        return escape(&inline(text));
    }
    format!("[{}]({})", escape(&inline(text)), self::url(url))
}

/// `- item` lines, blank items left out.
pub fn list(items: &[String]) -> String {
    let lines: Vec<String> =
        items.iter().map(|i| inline(i)).filter(|i| !i.is_empty()).map(|i| format!("- {i}")).collect();
    lines.join("\n")
}

/// A fenced code block, the fence longer than any backtick run inside.
pub fn fence(text: &str, info: &str) -> String {
    let fence = "`".repeat((longest_run(text) + 1).max(3));
    format!("{fence}{info}\n{}\n{fence}", text.trim_end_matches('\n'))
}

/// A URL with the characters that end a markdown link destination encoded.
pub fn url(url: &str) -> String {
    let mut out = String::new();
    for c in url.trim().chars() {
        match c {
            ' ' => out.push_str("%20"),
            '(' => out.push_str("%28"),
            ')' => out.push_str("%29"),
            '<' => out.push_str("%3C"),
            '>' => out.push_str("%3E"),
            '\t' => out.push_str("%09"),
            '\n' => out.push_str("%0A"),
            '\r' => out.push_str("%0D"),
            c => out.push(c),
        }
    }
    out
}

/// Link text for llms.txt: inline, with `\`, `[` and `]` escaped.
pub fn link_text(text: &str) -> String {
    inline(text).replace('\\', "\\\\").replace('[', "\\[").replace(']', "\\]")
}

/// An editor's free text as a block: no headings or setext rules, at most one blank line.
pub fn block(text: &str) -> String {
    let normalized = text.replace("\r\n", "\n");
    let lines: Vec<String> = normalized
        .split('\n')
        .map(|line| {
            let body = line.trim_start_matches([' ', '\t']);
            let hashes = body.chars().take_while(|c| *c == '#').count();
            if (1..=6).contains(&hashes) && body[hashes..].starts_with([' ', '\t']) {
                return body[hashes..].trim_start_matches([' ', '\t']).to_string();
            }
            let rule = body.trim_end_matches([' ', '\t']);
            if !rule.is_empty() && (rule.chars().all(|c| c == '=') || rule.chars().all(|c| c == '-')) {
                return String::new();
            }
            line.to_string()
        })
        .collect();
    let mut out = lines.join("\n");
    while out.contains("\n\n\n") {
        out = out.replace("\n\n\n", "\n\n");
    }
    out.trim().to_string()
}

fn longest_run(text: &str) -> usize {
    text.split(|c| c != '`').map(str::len).max().unwrap_or(0)
}
