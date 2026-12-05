//! UI strings: the PHP package's `resources/lang` copied to `lang/{locale}.json` by
//! `rust/bin/sync-lang`, looked up as `file.key.sub` (PHP's `tbtop-cms::file.key.sub`).
//! laravel-rust 0.1 has no translator, so this is a small one behind three functions:
//! [`t`], [`t_with`] and [`choice`]. A missing key falls back to `en`, then to the key.

use std::collections::HashMap;
use std::sync::OnceLock;

use serde_json::Value;

/// The locale every lookup falls back to.
pub const FALLBACK: &str = "en";

const BUNDLED: [(&str, &str); 2] =
    [("en", include_str!("../../lang/en.json")), ("uk", include_str!("../../lang/uk.json"))];

/// Strings only the Rust port has (checks that differ from PHP's), merged over the synced
/// catalogs: `{locale: {file: {...}}}`.
const OVERLAY: &str = include_str!("../../lang/rust.json");

fn catalogs() -> &'static HashMap<&'static str, Value> {
    static CATALOGS: OnceLock<HashMap<&'static str, Value>> = OnceLock::new();
    CATALOGS.get_or_init(|| {
        let overlay: Value = serde_json::from_str(OVERLAY).expect("lang/rust.json is JSON");
        BUNDLED
            .iter()
            .map(|(locale, json)| {
                let mut catalog: Value = serde_json::from_str(json).expect("bundled lang file is JSON");
                if let Some(extra) = overlay.get(*locale) {
                    merge(&mut catalog, extra);
                }
                (*locale, catalog)
            })
            .collect()
    })
}

fn merge(into: &mut Value, from: &Value) {
    match (into, from) {
        (Value::Object(into), Value::Object(from)) => {
            for (key, value) in from {
                merge(into.entry(key.clone()).or_insert(Value::Null), value);
            }
        }
        (into, from) => *into = from.clone(),
    }
}

/// The locales with bundled strings.
pub fn locales() -> Vec<&'static str> {
    BUNDLED.iter().map(|(locale, _)| *locale).collect()
}

/// `locale` when it has bundled strings, else [`FALLBACK`]: a `'static` locale to keep.
pub fn bundled(locale: &str) -> &'static str {
    BUNDLED.iter().map(|(l, _)| *l).find(|l| *l == locale).unwrap_or(FALLBACK)
}

fn lookup(locale: &str, key: &str) -> Option<&'static str> {
    let mut node = catalogs().get(locale)?;
    for part in key.split('.') {
        node = node.get(part)?;
    }
    node.as_str()
}

/// The raw line: `locale`, else [`FALLBACK`], else `None`.
fn line(locale: &str, key: &str) -> Option<&'static str> {
    lookup(locale, key).or_else(|| lookup(FALLBACK, key))
}

/// The string for `key` in `locale` (`"pages.actions.save"`); the key itself when no
/// locale has it.
pub fn t(locale: &str, key: &str) -> String {
    line(locale, key).map_or_else(|| key.to_string(), str::to_string)
}

/// [`t`] with Laravel's `:name` placeholders filled (`:Name` capitalizes, `:NAME`
/// upper-cases).
pub fn t_with(locale: &str, key: &str, replace: &[(&str, &str)]) -> String {
    fill(&t(locale, key), replace)
}

/// Laravel's `trans_choice`: the plural form of `key` for `count` (forms split by `|`; the
/// first whose `{n}` / `[a,b]` condition matches, else chosen by the locale's plural rule), `:count` filled in with the rest of `replace`.
pub fn choice(locale: &str, key: &str, count: i64, replace: &[(&str, &str)]) -> String {
    let Some(raw) = line(locale, key) else { return key.to_string() };
    let forms: Vec<&str> = raw.split('|').map(str::trim).collect();
    let form = forms
        .iter()
        .find_map(|form| interval(form).and_then(|(matches, rest)| matches(count).then_some(rest)))
        .or_else(|| {
            let plain: Vec<&str> = forms.iter().map(|f| interval(f).map_or(*f, |(_, rest)| rest)).collect();
            plain.get(plural_index(locale, count)).or(plain.last()).copied()
        })
        .unwrap_or(raw);
    let count = count.to_string();
    let mut all = vec![("count", count.as_str())];
    all.extend_from_slice(replace);
    fill(form, &all)
}

/// A form's explicit condition, Laravel's `{0} none|{1} one|[2,*] many`: whether a count
/// matches it, and the form without it.
fn interval(form: &str) -> Option<(impl Fn(i64) -> bool, &str)> {
    let (open, close) = match form.chars().next()? {
        '{' => ('{', '}'),
        '[' => ('[', ']'),
        _ => return None,
    };
    let end = form.find(close)?;
    let inside = &form[1..end];
    let rest = form[end + 1..].trim_start();
    let bound = |text: &str| match text.trim() {
        "*" => None,
        n => n.parse::<i64>().ok(),
    };
    let (low, high, set): (Option<i64>, Option<i64>, Vec<i64>) = match open {
        '{' => (None, None, inside.split(',').filter_map(|n| n.trim().parse().ok()).collect()),
        _ => {
            let (low, high) = inside.split_once(',')?;
            (bound(low), bound(high), Vec::new())
        }
    };
    let is_set = open == '{';
    Some((
        move |n: i64| match is_set {
            true => set.contains(&n),
            false => low.is_none_or(|l| n >= l) && high.is_none_or(|h| n <= h),
        },
        rest,
    ))
}

/// Which plural form: Laravel's `MessageSelector` rules for the bundled locales.
fn plural_index(locale: &str, n: i64) -> usize {
    let n = n.unsigned_abs();
    match locale {
        "uk" | "ru" | "be" => match (n % 10, n % 100) {
            (1, m) if m != 11 => 0,
            (2..=4, m) if !(12..=14).contains(&m) => 1,
            _ => 2,
        },
        _ => usize::from(n != 1),
    }
}

/// Fills `:name` placeholders, longest names first so `:count` never eats `:counter`.
fn fill(line: &str, replace: &[(&str, &str)]) -> String {
    let mut pairs: Vec<&(&str, &str)> = replace.iter().collect();
    pairs.sort_by_key(|(name, _)| std::cmp::Reverse(name.len()));
    let mut out = line.to_string();
    for (name, value) in pairs {
        out = out.replace(&format!(":{}", name.to_uppercase()), &value.to_uppercase());
        out = out.replace(&format!(":{}", capitalize(name)), &capitalize(value));
        out = out.replace(&format!(":{name}"), value);
    }
    out
}

fn capitalize(text: &str) -> String {
    let mut chars = text.chars();
    chars.next().map(|c| c.to_uppercase().chain(chars).collect()).unwrap_or_default()
}
