//! What the site reads from the database, behind a trait: `SqlStore` runs on Laravel for
//! Rust's query builder, `MemoryStore` holds rows from a fixture (parity tests).

use std::collections::HashMap;

use async_trait::async_trait;
use serde::{Deserialize, Serialize};
use serde_json::{Map, Value};

/// A `tbtop_pages` row, the columns the site needs.
#[derive(Clone, Debug, Default, Deserialize, Serialize, PartialEq)]
pub struct PageRow {
    pub id: i64,
    #[serde(rename = "type")]
    pub page_type: String,
    #[serde(default)]
    pub subtype: Option<String>,
    #[serde(default)]
    pub parent_id: Option<i64>,
    pub status: String,
    /// Unix seconds; the store converts its column type.
    #[serde(default)]
    pub published_at: Option<i64>,
    #[serde(default)]
    pub unpublish_at: Option<i64>,
    #[serde(default)]
    pub updated_at: Option<i64>,
    #[serde(default)]
    pub is_indexable: Option<bool>,
    #[serde(default)]
    pub seo: Option<Value>,
    #[serde(default)]
    pub system_key: Option<String>,
    #[serde(default)]
    pub content: Option<Value>,
    #[serde(default)]
    pub fields: Option<Value>,
    #[serde(default)]
    pub name: Option<Value>,
    #[serde(default)]
    pub title: Option<Value>,
    #[serde(default)]
    pub heading: Option<Value>,
    #[serde(default)]
    pub summary: Option<Value>,
    #[serde(default)]
    pub body: Option<Value>,
    #[serde(default)]
    pub image: Option<String>,
}

impl PageRow {
    /// Published, past `published_at`, before `unpublish_at` (PHP `scopeLive`).
    pub fn is_live(&self, now: i64) -> bool {
        self.status == "published"
            && self.published_at.is_none_or(|t| t <= now)
            && self.unpublish_at.is_none_or(|t| t > now)
    }

    /// A translatable column's locale map (`{"en": ..}`), empty when unset.
    pub fn translations(&self, column: &str) -> Map<String, Value> {
        let v = match column {
            "name" => &self.name,
            "title" => &self.title,
            "heading" => &self.heading,
            "summary" => &self.summary,
            "body" => &self.body,
            _ => &None,
        };
        v.as_ref().and_then(Value::as_object).cloned().unwrap_or_default()
    }
}

/// A `tbtop_languages` row.
#[derive(Clone, Debug, Deserialize, Serialize, PartialEq)]
pub struct LanguageRow {
    pub name: String,
    pub locale: String,
    #[serde(default)]
    pub og_locale: Option<String>,
    pub is_default: bool,
    pub is_frontend_active: bool,
}

/// A `tbtop_layouts` row: a layout's own values (`data`) or a blocks area (`content`).
#[derive(Clone, Debug, Default, Deserialize, Serialize, PartialEq)]
pub struct LayoutRow {
    pub slot: String,
    #[serde(default)]
    pub content: Option<Value>,
    #[serde(default)]
    pub data: Option<Value>,
}

#[derive(Debug, thiserror::Error)]
#[error("cms store: {0}")]
pub struct StoreError(pub String);

#[async_trait]
pub trait ContentStore: Send + Sync {
    /// Languages ordered by `sort_order`, then id; soft-deleted ones left out.
    async fn languages(&self) -> Result<Vec<LanguageRow>, StoreError>;
    async fn page_id_by_path(&self, locale: &str, path: &str) -> Result<Option<i64>, StoreError>;
    async fn page(&self, id: i64) -> Result<Option<PageRow>, StoreError>;
    async fn page_by_system_key(&self, key: &str) -> Result<Option<PageRow>, StoreError>;
    /// `page_id → path` in one locale.
    async fn paths(&self, locale: &str, ids: &[i64]) -> Result<HashMap<i64, String>, StoreError>;
    async fn layouts(&self) -> Result<Vec<LayoutRow>, StoreError>;
    /// `tbtop_settings` as `(key, raw JSON value)`, in id order.
    async fn settings(&self) -> Result<Vec<(String, Option<String>)>, StoreError>;
}

/// Rows held in memory (a parity fixture's DB input).
#[derive(Clone, Debug, Default, Deserialize)]
pub struct MemoryStore {
    pub languages: Vec<LanguageRow>,
    pub pages: Vec<PageRow>,
    /// `{page_id, locale, path}`
    pub page_slugs: Vec<SlugRow>,
    #[serde(default)]
    pub layouts: Vec<LayoutRow>,
    #[serde(default)]
    pub settings: Vec<(String, Option<String>)>,
}

#[derive(Clone, Debug, Deserialize, Serialize)]
pub struct SlugRow {
    pub page_id: i64,
    pub locale: String,
    pub path: String,
}

#[async_trait]
impl ContentStore for MemoryStore {
    async fn languages(&self) -> Result<Vec<LanguageRow>, StoreError> {
        Ok(self.languages.clone())
    }

    async fn page_id_by_path(&self, locale: &str, path: &str) -> Result<Option<i64>, StoreError> {
        Ok(self.page_slugs.iter().find(|s| s.locale == locale && s.path == path).map(|s| s.page_id))
    }

    async fn page(&self, id: i64) -> Result<Option<PageRow>, StoreError> {
        Ok(self.pages.iter().find(|p| p.id == id).cloned())
    }

    async fn page_by_system_key(&self, key: &str) -> Result<Option<PageRow>, StoreError> {
        Ok(self.pages.iter().find(|p| p.system_key.as_deref() == Some(key)).cloned())
    }

    async fn paths(&self, locale: &str, ids: &[i64]) -> Result<HashMap<i64, String>, StoreError> {
        Ok(self
            .page_slugs
            .iter()
            .filter(|s| s.locale == locale && ids.contains(&s.page_id))
            .map(|s| (s.page_id, s.path.clone()))
            .collect())
    }

    async fn layouts(&self) -> Result<Vec<LayoutRow>, StoreError> {
        Ok(self.layouts.clone())
    }

    async fn settings(&self) -> Result<Vec<(String, Option<String>)>, StoreError> {
        Ok(self.settings.clone())
    }
}

pub mod sql {
    //! `ContentStore` on Laravel for Rust's query builder (`db::table`).

    use super::*;
    use laravel::db::{self, col};
    use laravel::time::Timestamp;

    fn err(e: impl std::fmt::Display) -> StoreError {
        StoreError(e.to_string())
    }

    #[derive(db::FromRow)]
    struct PageRecord {
        id: i64,
        #[db(rename = "type")]
        page_type: String,
        subtype: Option<String>,
        parent_id: Option<i64>,
        status: String,
        published_at: Option<Timestamp>,
        unpublish_at: Option<Timestamp>,
        updated_at: Option<Timestamp>,
        is_indexable: bool,
        #[db(json)]
        seo: Option<Value>,
        system_key: Option<String>,
        #[db(json)]
        content: Option<Value>,
        #[db(json)]
        fields: Option<Value>,
        #[db(json)]
        name: Option<Value>,
        #[db(json)]
        title: Option<Value>,
        #[db(json)]
        heading: Option<Value>,
        #[db(json)]
        summary: Option<Value>,
        #[db(json)]
        body: Option<Value>,
        image: Option<String>,
    }

    impl From<PageRecord> for PageRow {
        fn from(r: PageRecord) -> Self {
            PageRow {
                id: r.id,
                page_type: r.page_type,
                subtype: r.subtype,
                parent_id: r.parent_id,
                status: r.status,
                published_at: r.published_at.map(|t| t.as_second()),
                unpublish_at: r.unpublish_at.map(|t| t.as_second()),
                updated_at: r.updated_at.map(|t| t.as_second()),
                is_indexable: Some(r.is_indexable),
                seo: r.seo,
                system_key: r.system_key,
                content: r.content,
                fields: r.fields,
                name: r.name,
                title: r.title,
                heading: r.heading,
                summary: r.summary,
                body: r.body,
                image: r.image,
            }
        }
    }

    #[derive(db::FromRow)]
    struct LanguageRecord {
        name: String,
        locale: String,
        og_locale: Option<String>,
        is_default: bool,
        is_frontend_active: bool,
    }

    #[derive(db::FromRow)]
    struct LayoutRecord {
        slot: String,
        #[db(json)]
        content: Option<Value>,
        #[db(json)]
        data: Option<Value>,
    }

    const PAGE_COLUMNS: [&str; 19] = [
        "id",
        "type",
        "subtype",
        "parent_id",
        "status",
        "published_at",
        "unpublish_at",
        "updated_at",
        "is_indexable",
        "seo",
        "system_key",
        "content",
        "fields",
        "name",
        "title",
        "heading",
        "summary",
        "body",
        "image",
    ];

    macro_rules! pages {
        () => {
            db::table("tbtop_pages").select(PAGE_COLUMNS).filter(col("deleted_at").is_null())
        };
    }

    /// The app's default connection.
    #[derive(Clone, Default)]
    pub struct SqlStore;

    #[async_trait]
    impl ContentStore for SqlStore {
        async fn languages(&self) -> Result<Vec<LanguageRow>, StoreError> {
            let rows: Vec<LanguageRecord> = db::table("tbtop_languages")
                .select(["name", "locale", "og_locale", "is_default", "is_frontend_active"])
                .filter(col("deleted_at").is_null())
                .order_by("sort_order")
                .order_by("id")
                .get()
                .await
                .map_err(err)?;
            Ok(rows
                .into_iter()
                .map(|r| LanguageRow {
                    name: r.name,
                    locale: r.locale,
                    og_locale: r.og_locale,
                    is_default: r.is_default,
                    is_frontend_active: r.is_frontend_active,
                })
                .collect())
        }

        async fn page_id_by_path(&self, locale: &str, path: &str) -> Result<Option<i64>, StoreError> {
            db::table("tbtop_page_slugs")
                .filter(col("locale").eq(locale) & col("path").eq(path))
                .value("page_id")
                .await
                .map_err(err)
        }

        async fn page(&self, id: i64) -> Result<Option<PageRow>, StoreError> {
            let row: Option<PageRecord> = pages!().filter(col("id").eq(id)).first().await.map_err(err)?;
            Ok(row.map(PageRow::from))
        }

        async fn page_by_system_key(&self, key: &str) -> Result<Option<PageRow>, StoreError> {
            let row: Option<PageRecord> = pages!().filter(col("system_key").eq(key)).first().await.map_err(err)?;
            Ok(row.map(PageRow::from))
        }

        async fn paths(&self, locale: &str, ids: &[i64]) -> Result<HashMap<i64, String>, StoreError> {
            let rows: Vec<(i64, String)> = db::table("tbtop_page_slugs")
                .select(["page_id", "path"])
                .filter(col("locale").eq(locale) & col("page_id").is_in(ids))
                .get()
                .await
                .map_err(err)?;
            Ok(rows.into_iter().collect())
        }

        async fn layouts(&self) -> Result<Vec<LayoutRow>, StoreError> {
            let rows: Vec<LayoutRecord> =
                db::table("tbtop_layouts").select(["slot", "content", "data"]).get().await.map_err(err)?;
            Ok(rows.into_iter().map(|r| LayoutRow { slot: r.slot, content: r.content, data: r.data }).collect())
        }

        async fn settings(&self) -> Result<Vec<(String, Option<String>)>, StoreError> {
            db::table("tbtop_settings").select(["key", "value"]).order_by("id").get().await.map_err(err)
        }
    }
}

pub mod golden {
    //! Loads a PHP golden fixture's `input.json` (raw SQLite rows: JSON columns as strings,
    //! booleans as 0/1, `Y-m-d H:i:s` UTC timestamps) into a [`MemoryStore`].

    use super::*;
    use chrono::NaiveDateTime;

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
        let now = input["now"]
            .as_str()
            .and_then(|s| chrono::DateTime::parse_from_rfc3339(s).ok())
            .map_or(0, |t| t.timestamp());
        let mut languages: Vec<(i64, i64, LanguageRow)> = rows(input, "tbtop_languages")
            .map(|r| {
                let row = LanguageRow {
                    name: str_col(&r["name"]).unwrap_or_default(),
                    locale: str_col(&r["locale"]).unwrap_or_default(),
                    og_locale: str_col(&r["og_locale"]),
                    is_default: bool_col(&r["is_default"]),
                    is_frontend_active: bool_col(&r["is_frontend_active"]),
                };
                (r["sort_order"].as_i64().unwrap_or(0), r["id"].as_i64().unwrap_or(0), row)
            })
            .collect();
        languages.sort_by_key(|(sort, id, _)| (*sort, *id));

        let pages = rows(input, "tbtop_pages")
            .map(|r| PageRow {
                id: r["id"].as_i64().unwrap_or(0),
                page_type: str_col(&r["type"]).unwrap_or_default(),
                subtype: str_col(&r["subtype"]),
                parent_id: r["parent_id"].as_i64(),
                status: str_col(&r["status"]).unwrap_or_default(),
                published_at: time_col(&r["published_at"]),
                unpublish_at: time_col(&r["unpublish_at"]),
                updated_at: time_col(&r["updated_at"]),
                is_indexable: Some(bool_col(&r["is_indexable"])),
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
            })
            .collect();
        let page_slugs = rows(input, "tbtop_page_slugs")
            .map(|r| SlugRow {
                page_id: r["page_id"].as_i64().unwrap_or(0),
                locale: str_col(&r["locale"]).unwrap_or_default(),
                path: str_col(&r["path"]).unwrap_or_default(),
            })
            .collect();
        let layouts = rows(input, "tbtop_layouts")
            .map(|r| LayoutRow {
                slot: str_col(&r["slot"]).unwrap_or_default(),
                content: json_col(&r["content"]),
                data: json_col(&r["data"]),
            })
            .collect();
        let settings = rows(input, "tbtop_settings")
            .map(|r| (str_col(&r["key"]).unwrap_or_default(), str_col(&r["value"])))
            .collect();
        let store = MemoryStore {
            languages: languages.into_iter().map(|(_, _, l)| l).collect(),
            pages,
            page_slugs,
            layouts,
            settings,
        };
        (store, now)
    }
}
