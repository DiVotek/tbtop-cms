//! What the site advertises to crawlers and agents: markdown twins, llms.txt, content
//! signals. Ports PHP `LlmsTxtSettings`, `IndexingSetting` and `ContentSignals`.

use serde_json::{Map, Value};

pub(crate) struct Discovery {
    /// `seo.indexing_enabled` (default on).
    pub indexing: bool,
    /// Markdown twins are served (`seo.markdown.enabled`, and indexing on).
    pub markdown: bool,
    /// llms.txt is served (`seo.llms_txt.enabled`, and indexing on).
    pub llms: bool,
    /// The `Content-Signal` value, when `seo.content_signals.enabled`.
    pub signals: Option<String>,
    /// The editor's extra `robots.txt` lines (`seo.robots_extra`).
    pub robots_extra: Option<String>,
}

const SIGNALS: [(&str, &str, bool); 3] = [
    ("search", "seo.content_signals.search", true),
    ("ai-input", "seo.content_signals.ai_input", true),
    ("ai-train", "seo.content_signals.ai_train", false),
];

impl Discovery {
    pub(crate) fn new(settings: &Map<String, Value>) -> Self {
        let on = |key: &str, default: bool| settings.get(key).filter(|v| !v.is_null()).map_or(default, truthy);
        let indexing = on("seo.indexing_enabled", true);
        let signals = on("seo.content_signals.enabled", false).then(|| {
            let parts =
                SIGNALS.map(|(name, key, default)| format!("{name}={}", if on(key, default) { "yes" } else { "no" }));
            parts.join(", ")
        });
        Self {
            indexing,
            markdown: indexing && on("seo.markdown.enabled", false),
            llms: indexing && on("seo.llms_txt.enabled", false),
            signals,
            robots_extra: settings.get("seo.robots_extra").and_then(Value::as_str).map(str::to_string),
        }
    }
}

/// PHP's `(bool)` cast of a decoded setting.
pub(crate) fn truthy(value: &Value) -> bool {
    match value {
        Value::Null => false,
        Value::Bool(b) => *b,
        Value::Number(n) => n.as_f64().is_some_and(|f| f != 0.0),
        Value::String(s) => !(s.is_empty() || s == "0"),
        Value::Array(a) => !a.is_empty(),
        Value::Object(_) => true,
    }
}
