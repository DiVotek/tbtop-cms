//! What a block's `collection` field stores (`{mode, limit?, ids?}`) and how it picks from
//! the resolved entries. A port of PHP `CollectionValue`, `PickMode` and `EntryList`.

use serde_json::{Map, Value};

/// How a `collection` field picks its entries; the editor chooses one per block.
#[derive(Clone, Copy, Debug, PartialEq, Eq)]
pub enum PickMode {
    All,
    Latest,
    Related,
    Manual,
}

impl PickMode {
    pub const ALL: [Self; 4] = [Self::All, Self::Latest, Self::Related, Self::Manual];

    pub fn as_str(self) -> &'static str {
        match self {
            Self::All => "all",
            Self::Latest => "latest",
            Self::Related => "related",
            Self::Manual => "manual",
        }
    }

    pub fn parse(value: &str) -> Option<Self> {
        Self::ALL.into_iter().find(|m| m.as_str() == value)
    }
}

/// A parsed stored value. Parsing never fails: an unknown or missing mode falls back to the
/// first allowed one, so a block added before the editor touched the field still lists.
#[derive(Clone, Debug, PartialEq, Eq)]
pub struct CollectionValue {
    pub mode: PickMode,
    pub limit: usize,
    pub ids: Vec<i64>,
}

impl CollectionValue {
    pub const DEFAULT_LIMIT: usize = 3;

    /// `allowed` is never empty.
    pub fn from(value: &Value, allowed: &[PickMode]) -> Self {
        let mode = value.get("mode").and_then(Value::as_str).and_then(PickMode::parse);
        let mode = mode.filter(|m| allowed.contains(m)).unwrap_or(allowed[0]);
        let limit = match value.get("limit") {
            Some(Value::Number(n)) => n.as_u64().map(|n| n as usize),
            Some(Value::String(s)) if !s.is_empty() && s.bytes().all(|b| b.is_ascii_digit()) => s.parse().ok(),
            _ => None,
        };
        let limit = limit.map_or(Self::DEFAULT_LIMIT, |l| l.max(1));
        Self { mode, limit, ids: ids(value.get("ids").unwrap_or(&Value::Null)) }
    }
}

/// Positive ids, numbers or digit strings, first occurrence kept.
pub(crate) fn ids(raw: &Value) -> Vec<i64> {
    let mut out = Vec::new();
    for id in raw.as_array().into_iter().flatten() {
        let id = match id {
            Value::Number(n) => n.as_i64(),
            Value::String(s) if !s.is_empty() && s.len() <= 18 && s.bytes().all(|b| b.is_ascii_digit()) => {
                s.parse().ok()
            }
            _ => None,
        };
        if let Some(id) = id.filter(|id| *id > 0 && !out.contains(id)) {
            out.push(id);
        }
    }
    out
}

type Entry = Map<String, Value>;

fn id(entry: &Entry) -> i64 {
    entry.get("id").and_then(Value::as_i64).unwrap_or(0)
}

/// The newest first, by creation (id).
pub(crate) fn latest(entries: &[Entry], count: usize) -> Vec<Entry> {
    let mut sorted = entries.to_vec();
    sorted.sort_by_key(|e| std::cmp::Reverse(id(e)));
    sorted.truncate(count);
    sorted
}

/// Entries whose resolved `pages` field `field` holds `page`. Empty without either.
pub(crate) fn related_to(entries: &[Entry], field: Option<&str>, page: Option<i64>) -> Vec<Entry> {
    let (Some(field), Some(page)) = (field, page) else { return Vec::new() };
    let page = page.to_string();
    entries
        .iter()
        .filter(|e| {
            let mut refs = e.get(field).and_then(Value::as_array).into_iter().flatten();
            refs.any(|r| r.get("id").and_then(Value::as_str) == Some(page.as_str()))
        })
        .cloned()
        .collect()
}

/// The entries with these ids, in the order given; unknown ids (drafts, deleted) skipped.
pub(crate) fn only(entries: &[Entry], ids: &[i64]) -> Vec<Entry> {
    ids.iter().filter_map(|want| entries.iter().find(|e| id(e) == *want).cloned()).collect()
}
