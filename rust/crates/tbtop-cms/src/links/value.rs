//! A stored link value, parsed and checked. A port of PHP `LinkValue` + `LinkTarget`.

use serde::de::Error as _;
use serde::{Deserialize, Deserializer, Serialize};
use serde_json::{Map, Value};

#[derive(Clone, Copy, Debug, PartialEq, Eq, Serialize)]
#[serde(rename_all = "lowercase")]
pub enum LinkType {
    Page,
    External,
    Email,
    Phone,
}

impl LinkType {
    fn parse(raw: &str) -> Option<Self> {
        Some(match raw {
            "page" => Self::Page,
            "external" => Self::External,
            "email" => Self::Email,
            "phone" => Self::Phone,
            _ => return None,
        })
    }

    pub fn as_str(self) -> &'static str {
        match self {
            Self::Page => "page",
            Self::External => "external",
            Self::Email => "email",
            Self::Phone => "phone",
        }
    }
}

/// `{type, page, anchor, value, label}` as the editor stores it.
#[derive(Clone, Debug, PartialEq)]
pub struct LinkValue {
    pub kind: LinkType,
    pub page: Option<String>,
    pub value: Option<String>,
    pub anchor: Option<String>,
    /// Locale → text; a plain string is stored under `*`.
    pub labels: Option<Vec<(String, String)>>,
}

/// As lenient as [`LinkValue::parse`]: the page id as a number or a string, the label as a
/// string or a locale map; extra keys are ignored.
impl<'de> Deserialize<'de> for LinkValue {
    fn deserialize<D: Deserializer<'de>>(deserializer: D) -> Result<Self, D::Error> {
        let raw = Value::deserialize(deserializer)?;
        Self::parse(&raw).ok_or_else(|| D::Error::custom("expected a link: {type: page|external|email|phone, ..}"))
    }
}

/// Schemes an external link may use besides http(s).
const SCHEMES: [&str; 5] = ["viber", "tg", "whatsapp", "skype", "sms"];

impl LinkValue {
    pub fn parse(raw: &Value) -> Option<Self> {
        let raw = raw.as_object()?;
        let kind = LinkType::parse(raw.get("type")?.as_str()?)?;
        let field = |key: &str| raw.get(key).and_then(scalar);
        let is_page = kind == LinkType::Page;
        Some(Self {
            kind,
            page: if is_page { field("page") } else { None },
            value: if is_page { None } else { field("value") },
            anchor: if is_page { field("anchor") } else { None },
            labels: raw.get("label").and_then(labels),
        })
    }

    /// The authored text: the locale, the fallback, `*`, then the first one stored.
    pub fn label(&self, locale: &str, fallback: &str) -> Option<String> {
        let labels = self.labels.as_ref()?;
        let find = |key: &str| labels.iter().find(|(k, _)| k == key).map(|(_, v)| v.clone());
        find(locale).or_else(|| find(fallback)).or_else(|| find("*")).or_else(|| labels.first().map(|(_, v)| v.clone()))
    }

    /// Revalidated at render too: block data can be imported or hand-edited, and an
    /// external value is emitted as the href verbatim.
    pub fn is_well_formed(&self) -> bool {
        match self.kind {
            LinkType::Page => self.page_is_well_formed(),
            LinkType::External => self.value.as_deref().is_some_and(external_is_valid),
            LinkType::Email => self.value.as_deref().is_some_and(email_is_valid),
            LinkType::Phone => self.value.as_deref().is_some_and(phone_is_valid),
        }
    }

    pub fn page_id(&self) -> Option<i64> {
        self.page.as_deref()?.parse().ok()
    }

    /// `+` and the digits of a phone value.
    pub fn tel_number(&self) -> String {
        let value = self.value.as_deref().unwrap_or_default();
        let digits: String = value.chars().filter(char::is_ascii_digit).collect();
        if value.trim().starts_with('+') { format!("+{digits}") } else { digits }
    }

    fn page_is_well_formed(&self) -> bool {
        let digits = self.page.as_deref().is_some_and(|p| !p.is_empty() && p.chars().all(|c| c.is_ascii_digit()));
        let anchor_ok = self
            .anchor
            .as_deref()
            .is_none_or(|a| !a.is_empty() && a.chars().all(|c| c.is_ascii_alphanumeric() || c == '_' || c == '-'));
        digits && anchor_ok
    }
}

/// A trimmed non-empty string, or an integer as text.
fn scalar(raw: &Value) -> Option<String> {
    match raw {
        Value::Number(n) if n.is_i64() => Some(n.to_string()),
        Value::String(s) => Some(s.trim().to_string()).filter(|s| !s.is_empty()),
        _ => None,
    }
}

fn labels(raw: &Value) -> Option<Vec<(String, String)>> {
    if let Some(one) = scalar(raw) {
        return Some(vec![("*".into(), one)]);
    }
    let map: &Map<String, Value> = raw.as_object()?;
    let labels: Vec<(String, String)> =
        map.iter().filter_map(|(locale, text)| scalar(text).map(|t| (locale.clone(), t))).collect();
    (!labels.is_empty()).then_some(labels)
}

/// An absolute http(s) URL with a host, or one of [`SCHEMES`] (PHP `FILTER_VALIDATE_URL`,
/// approximated: no whitespace, a non-empty host).
fn external_is_valid(value: &str) -> bool {
    if value.chars().any(char::is_whitespace) {
        return false;
    }
    let lower = value.to_ascii_lowercase();
    for prefix in ["http://", "https://"] {
        if let Some(rest) = lower.strip_prefix(prefix) {
            let host = rest.split(['/', '?', '#']).next().unwrap_or_default();
            return !host.is_empty();
        }
    }
    SCHEMES.iter().any(|scheme| {
        lower
            .strip_prefix(scheme)
            .and_then(|r| r.strip_prefix(':'))
            .is_some_and(|r| !r.trim_start_matches("//").is_empty())
    })
}

/// One `@`, a local part and a dotted domain (PHP `FILTER_VALIDATE_EMAIL`, approximated).
fn email_is_valid(value: &str) -> bool {
    let Some((local, domain)) = value.split_once('@') else { return false };
    !local.is_empty()
        && !domain.contains('@')
        && domain.contains('.')
        && !domain.starts_with('.')
        && !domain.ends_with('.')
        && !value.chars().any(char::is_whitespace)
}

/// 5–40 of `+` (leading), digits, spaces, `()` and `-`, with 6–20 digits.
fn phone_is_valid(value: &str) -> bool {
    let body = value.strip_prefix('+').unwrap_or(value);
    let shape = (5..=40).contains(&value.len()) && body.chars().all(|c| c.is_ascii_digit() || " ()-".contains(c));
    let digits = value.chars().filter(char::is_ascii_digit).count();
    shape && (6..=20).contains(&digits)
}
