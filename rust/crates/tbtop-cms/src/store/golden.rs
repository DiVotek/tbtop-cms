//! Loads a PHP golden fixture's `input.json` (raw SQLite rows: JSON columns as strings,
//! booleans as 0/1, `Y-m-d H:i:s` UTC timestamps) into a [`MemoryStore`].

use std::sync::RwLock;

use chrono::NaiveDateTime;
use serde_json::Value;

use super::{ApiTokenRow, LanguageRow, LayoutRow, MediaRow, MemoryStore, PageRow, RedirectRow, SlugRow};

fn json_col(v: &Value) -> Option<Value> {
    match v {
        Value::String(s) => serde_json::from_str(s).ok(),
        Value::Null => None,
        other => Some(other.clone()),
    }
}

fn time_col(v: &Value) -> Option<i64> {
    let s = v.as_str()?;
    NaiveDateTime::parse_from_str(s, "%Y-%m-%d %H:%M:%S").ok().map(|t| t.and_utc().timestamp())
}

fn bool_col(v: &Value) -> bool {
    matches!(v, Value::Bool(true)) || v.as_i64() == Some(1)
}

fn str_col(v: &Value) -> Option<String> {
    v.as_str().map(str::to_string)
}

fn rows<'a>(input: &'a Value, table: &str) -> impl Iterator<Item = &'a Value> {
    input["tables"][table].as_array().into_iter().flatten().filter(|r| r["deleted_at"].is_null())
}

/// The store, and the frozen "now" (Unix seconds) the fixture was captured at.
pub fn load(input: &Value) -> (MemoryStore, i64) {
    let now =
        input["now"].as_str().and_then(|s| chrono::DateTime::parse_from_rfc3339(s).ok()).map_or(0, |t| t.timestamp());
    let mut languages: Vec<(i64, i64, LanguageRow)> = rows(input, "tbtop_languages")
        .map(|r| {
            let row = LanguageRow {
                name: str_col(&r["name"]).unwrap_or_default(),
                locale: str_col(&r["locale"]).unwrap_or_default(),
                og_locale: str_col(&r["og_locale"]),
                is_default: bool_col(&r["is_default"]),
                is_admin_active: bool_col(&r["is_admin_active"]),
                is_frontend_active: bool_col(&r["is_frontend_active"]),
            };
            (r["sort_order"].as_i64().unwrap_or(0), r["id"].as_i64().unwrap_or(0), row)
        })
        .collect();
    languages.sort_by_key(|(sort, id, _)| (*sort, *id));

    let pages: Vec<PageRow> = rows(input, "tbtop_pages")
        .map(|r| PageRow {
            id: r["id"].as_i64().unwrap_or(0),
            page_type: str_col(&r["type"]).unwrap_or_default(),
            subtype: str_col(&r["subtype"]),
            parent_id: r["parent_id"].as_i64(),
            status: str_col(&r["status"]).unwrap_or_default(),
            published_at: time_col(&r["published_at"]),
            unpublish_at: time_col(&r["unpublish_at"]),
            updated_at: time_col(&r["updated_at"]),
            created_at: time_col(&r["created_at"]),
            is_indexable: Some(bool_col(&r["is_indexable"])),
            is_system: bool_col(&r["is_system"]),
            seo: json_col(&r["seo"]),
            system_key: str_col(&r["system_key"]),
            content: json_col(&r["content"]),
            fields: json_col(&r["fields"]),
            name: json_col(&r["name"]),
            title: json_col(&r["title"]),
            heading: json_col(&r["heading"]),
            summary: json_col(&r["summary"]),
            body: json_col(&r["body"]),
            image: str_col(&r["image"]),
            sort_order: r["sort_order"].as_i64().unwrap_or(0),
        })
        .collect();
    let page_slugs = rows(input, "tbtop_page_slugs")
        .map(|r| SlugRow {
            page_id: r["page_id"].as_i64().unwrap_or(0),
            locale: str_col(&r["locale"]).unwrap_or_default(),
            slug: str_col(&r["slug"]).unwrap_or_default(),
            path: str_col(&r["path"]).unwrap_or_default(),
        })
        .collect();
    let layouts = rows(input, "tbtop_layouts")
        .map(|r| LayoutRow {
            slot: str_col(&r["slot"]).unwrap_or_default(),
            content: json_col(&r["content"]),
            data: json_col(&r["data"]),
            updated_at: time_col(&r["updated_at"]),
        })
        .collect();
    let redirects = input["tables"]["tbtop_redirects"]
        .as_array()
        .into_iter()
        .flatten()
        .map(|r| RedirectRow {
            id: r["id"].as_i64().unwrap_or(0),
            locale: str_col(&r["locale"]),
            from_path: str_col(&r["from_path"]).unwrap_or_default(),
            to_path: str_col(&r["to_path"]).unwrap_or_default(),
            status_code: r["status_code"].as_u64().and_then(|c| u16::try_from(c).ok()).unwrap_or(301),
            is_auto: bool_col(&r["is_auto"]),
            ..RedirectRow::default()
        })
        .collect();
    let api_tokens = rows(input, "personal_access_tokens")
        .map(|r| ApiTokenRow {
            id: r["id"].as_i64().unwrap_or(0),
            name: str_col(&r["name"]).unwrap_or_default(),
            tokenable_id: r["tokenable_id"].as_i64(),
            token: str_col(&r["token"]).unwrap_or_default(),
            abilities: json_col(&r["abilities"]).and_then(|a| serde_json::from_value(a).ok()).unwrap_or_default(),
            expires_at: time_col(&r["expires_at"]),
            last_used_at: time_col(&r["last_used_at"]),
        })
        .collect();
    let media = rows(input, "tbtop_media")
        .map(|r| MediaRow {
            id: r["id"].as_i64().unwrap_or(0),
            disk: str_col(&r["disk"]).unwrap_or_else(|| "public".into()),
            path: str_col(&r["path"]).unwrap_or_default(),
            mime: str_col(&r["mime"]).unwrap_or_default(),
            alt: str_col(&r["alt"]),
            width: r["width"].as_i64(),
            height: r["height"].as_i64(),
            sizes: json_col(&r["sizes"]),
        })
        .collect();
    let settings =
        rows(input, "tbtop_settings").map(|r| (str_col(&r["key"]).unwrap_or_default(), str_col(&r["value"]))).collect();
    let store = MemoryStore {
        languages: languages.into_iter().map(|(_, _, l)| l).collect::<Vec<_>>().into(),
        pages: RwLock::new(pages),
        page_slugs: RwLock::new(page_slugs),
        layouts: RwLock::new(layouts),
        redirects: RwLock::new(redirects),
        settings: RwLock::new(settings),
        submissions: RwLock::default(),
        notification_log: RwLock::default(),
        bells: RwLock::default(),
        api_tokens: RwLock::new(api_tokens),
        media: RwLock::new(media),
        entries: RwLock::default(),
        not_found: RwLock::default(),
        shared_blocks: RwLock::default(),
        profiles: RwLock::default(),
    };
    (store, now)
}
