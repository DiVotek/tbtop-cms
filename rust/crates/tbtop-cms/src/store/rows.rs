//! The rows the site reads.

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
    pub created_at: Option<i64>,
    #[serde(default)]
    pub is_indexable: Option<bool>,
    /// Home and the error pages: never reached through a parent or a tree, never deleted.
    #[serde(default)]
    pub is_system: bool,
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
    /// Order among siblings.
    #[serde(default)]
    pub sort_order: i64,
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

    /// The site root at `/`, whose slug is always empty.
    pub fn is_home(&self) -> bool {
        self.system_key.as_deref() == Some("home")
    }

    /// The name in `locale`, else any filled one.
    pub fn name_in(&self, locale: &str) -> Option<String> {
        let names = self.translations("name");
        let filled = |v: &&Value| v.as_str().is_some_and(|t| !t.trim().is_empty());
        names
            .get(locale)
            .filter(filled)
            .or_else(|| names.values().find(filled))
            .and_then(Value::as_str)
            .map(str::to_string)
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
    /// Editable in the admin (a locale may be written before the site shows it).
    #[serde(default)]
    pub is_admin_active: bool,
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
    /// The last save (Unix seconds).
    #[serde(default)]
    pub updated_at: Option<i64>,
}

/// A `tbtop_page_slugs` row: the page's own segment (`slug`) and its full `path`.
#[derive(Clone, Debug, Default, Deserialize, Serialize, PartialEq)]
pub struct SlugRow {
    pub page_id: i64,
    pub locale: String,
    #[serde(default)]
    pub slug: String,
    pub path: String,
}

/// A `personal_access_tokens` row (the table Sanctum keeps): `token` is the sha256 of the
/// plain part of `{id}|{plain}`.
#[derive(Clone, Debug, Default, Deserialize, Serialize, PartialEq)]
pub struct ApiTokenRow {
    /// 0 for a row not stored yet.
    #[serde(default)]
    pub id: i64,
    pub name: String,
    #[serde(default)]
    pub tokenable_id: Option<i64>,
    pub token: String,
    pub abilities: Vec<String>,
    #[serde(default)]
    pub expires_at: Option<i64>,
    #[serde(default)]
    pub last_used_at: Option<i64>,
}

/// A `tbtop_redirects` row: `from_path` → `to_path` (a path or an absolute URL).
#[derive(Clone, Debug, Default, Deserialize, Serialize, PartialEq)]
pub struct RedirectRow {
    /// 0 for a row not stored yet.
    #[serde(default)]
    pub id: i64,
    /// `None` applies to every locale.
    #[serde(default)]
    pub locale: Option<String>,
    pub from_path: String,
    pub to_path: String,
    pub status_code: u16,
    /// Created by a slug change rather than by an editor.
    #[serde(default)]
    pub is_auto: bool,
    /// The API token that created it: only that token may delete it through the API.
    #[serde(default)]
    pub created_via_token_id: Option<i64>,
    #[serde(default)]
    pub created_at: Option<i64>,
}

/// Where a submission's delivery stands (PHP `SubmissionStatus`).
#[derive(Clone, Copy, Debug, Default, Deserialize, Serialize, PartialEq, Eq)]
#[serde(rename_all = "lowercase")]
pub enum SubmissionStatus {
    #[default]
    Pending,
    /// Claimed by a delivery run.
    Processing,
    Handled,
    Failed,
}

/// Where a submission sits in the manager's workflow (PHP `LeadStatus`); only `New`
/// counts as unread.
#[derive(Clone, Copy, Debug, Default, Deserialize, Serialize, PartialEq, Eq)]
#[serde(rename_all = "lowercase")]
pub enum LeadStatus {
    #[default]
    New,
    Read,
    Processed,
    Discarded,
}

macro_rules! text_enum {
    ($name:ident { $($variant:ident => $text:literal),+ $(,)? }) => {
        impl $name {
            pub const ALL: &'static [Self] = &[$(Self::$variant),+];

            pub fn as_str(self) -> &'static str {
                match self { $(Self::$variant => $text),+ }
            }

            pub fn parse(text: &str) -> Option<Self> {
                match text { $($text => Some(Self::$variant),)+ _ => None }
            }
        }
    };
}

text_enum!(SubmissionStatus { Pending => "pending", Processing => "processing", Handled => "handled", Failed => "failed" });
text_enum!(LeadStatus { New => "new", Read => "read", Processed => "processed", Discarded => "discarded" });

/// A `tbtop_form_submissions` row.
#[derive(Clone, Debug, Default, Deserialize, Serialize, PartialEq)]
pub struct SubmissionRow {
    /// 0 for a row not stored yet.
    #[serde(default)]
    pub id: i64,
    pub page_id: Option<i64>,
    /// The placed block's id (or a form's name).
    pub block_id: String,
    pub kind: String,
    pub locale: String,
    /// The validated fields, in the order the form's rules list them.
    pub payload: Map<String, Value>,
    pub status: SubmissionStatus,
    pub lead_status: LeadStatus,
    pub error: Option<String>,
    /// When the block's own handler succeeded (Unix seconds); a retry never runs it again.
    pub handled_at: Option<i64>,
    pub created_at: Option<i64>,
    pub updated_at: Option<i64>,
}

/// A `tbtop_notification_log` row: one notification to one recipient on one channel.
#[derive(Clone, Debug, Default, Deserialize, Serialize, PartialEq)]
pub struct NotificationLogRow {
    /// 0 for a row not stored yet.
    #[serde(default)]
    pub id: i64,
    #[serde(rename = "type")]
    pub notification_type: String,
    pub channel: String,
    pub audience: String,
    /// An email, a chat id, or `panel` for the admin bell.
    pub recipient: String,
    pub locale: String,
    /// `pending`, `sent` or `failed`.
    pub status: String,
    pub error: Option<String>,
    pub sent_at: Option<i64>,
    pub created_at: Option<i64>,
}

/// A `tbtop_bell_notifications` row: an entry in the admin header's bell.
#[derive(Clone, Debug, Default, Deserialize, Serialize, PartialEq)]
pub struct BellRow {
    /// A UUID.
    pub id: String,
    /// The staff user it is for; `None` shows it to every user of the panel.
    pub user_id: Option<String>,
    pub title: String,
    pub body: Option<String>,
    /// `[{label, url}]`.
    pub actions: Value,
    pub read_at: Option<i64>,
    pub created_at: Option<i64>,
}

/// A `tbtop_media` row (tbtop/admin's media library), the columns the site needs.
#[derive(Clone, Debug, Default, Deserialize, Serialize, PartialEq)]
pub struct MediaRow {
    pub id: i64,
    /// The storage disk the file is on (`public`).
    #[serde(default = "public_disk")]
    pub disk: String,
    pub path: String,
    #[serde(default)]
    pub mime: String,
    #[serde(default)]
    pub alt: Option<String>,
    #[serde(default)]
    pub width: Option<i64>,
    #[serde(default)]
    pub height: Option<i64>,
    /// The resized variants by profile: `{"thumb": {path, width, height}}`.
    #[serde(default)]
    pub sizes: Option<Value>,
}

fn public_disk() -> String {
    "public".into()
}

/// A `tbtop_entries` row: one entry of a collection.
#[derive(Clone, Debug, Default, Deserialize, Serialize, PartialEq)]
pub struct EntryRow {
    /// 0 for a row not stored yet.
    #[serde(default)]
    pub id: i64,
    pub collection: String,
    /// Field values by name; translatable ones as locale maps.
    #[serde(default)]
    pub data: Map<String, Value>,
    /// The title field in the default locale, for the admin list and the pickers.
    #[serde(default)]
    pub title: String,
    /// `draft` or `published`.
    pub status: String,
    #[serde(default)]
    pub sort_order: i64,
    #[serde(default)]
    pub lock_version: i64,
    #[serde(default)]
    pub updated_at: Option<i64>,
}

impl EntryRow {
    pub const DRAFT: &'static str = "draft";
    pub const PUBLISHED: &'static str = "published";

    pub fn is_published(&self) -> bool {
        self.status == Self::PUBLISHED
    }
}

/// A 404 the site answered, as the handler saw it: the path without its locale prefix.
#[derive(Clone, Debug, Default, PartialEq)]
pub struct NotFoundHit {
    pub locale: String,
    pub path: String,
    pub referer: Option<String>,
    pub user_agent: Option<String>,
}

/// A `tbtop_not_found_hits` row: one path's misses, counted.
#[derive(Clone, Debug, Default, Deserialize, Serialize, PartialEq)]
pub struct NotFoundRow {
    pub id: i64,
    /// Empty when the locale could not be told.
    pub locale: String,
    pub path: String,
    pub hits: i64,
    pub last_referer: Option<String>,
    pub last_user_agent: Option<String>,
    pub first_seen_at: i64,
    pub last_seen_at: i64,
    pub is_ignored: bool,
    /// A redirect from this path in its locale, or in every locale, exists.
    #[serde(default)]
    pub has_redirect: bool,
}

/// Which 404 rows to list, newest first.
#[derive(Clone, Debug, Default, PartialEq)]
pub struct NotFoundFilter {
    /// `Some(false)` the active ones, `Some(true)` the ignored ones, `None` both.
    pub ignored: Option<bool>,
    pub min_hits: Option<i64>,
    /// Seen at or after (Unix seconds).
    pub since: Option<i64>,
    pub locale: Option<String>,
    pub has_redirect: Option<bool>,
    pub offset: u64,
    pub limit: u64,
}

/// A `tbtop_shared_blocks` row: one block's content that pages and layouts place by reference
/// (`{"id", "kind", "shared": id}` in their block list).
#[derive(Clone, Debug, Default, Deserialize, Serialize, PartialEq)]
pub struct SharedBlockRow {
    /// 0 for a row not stored yet.
    #[serde(default)]
    pub id: i64,
    pub name: String,
    pub kind: String,
    /// What a page row stores under `data`: field values by name, translatable ones as
    /// locale maps.
    #[serde(default)]
    pub data: Map<String, Value>,
    #[serde(default)]
    pub lock_version: i64,
    #[serde(default)]
    pub updated_at: Option<i64>,
}

/// A page as the health checks scan it: soft-deleted pages too.
#[derive(Clone, Debug, Default, PartialEq)]
pub struct PageScan {
    pub id: i64,
    pub page_type: String,
    pub content: Option<Value>,
}

/// What a layout save writes into a `tbtop_layouts` row.
#[derive(Clone, Debug, PartialEq)]
pub enum LayoutWrite {
    /// A block list: the row of an area (`{layout}.{field}`).
    Content(Value),
    /// A layout's own values: the row keyed by the layout.
    Data(Value),
}

/// Where a shared block is placed: a page (soft-deleted ones too) or a layout slot.
#[derive(Clone, Debug, PartialEq)]
pub enum SharedPlacement {
    Page { id: i64, name: Option<Value>, shared: i64 },
    Layout { slot: String, shared: i64 },
}

impl SharedPlacement {
    pub fn shared(&self) -> i64 {
        match self {
            Self::Page { shared, .. } | Self::Layout { shared, .. } => *shared,
        }
    }
}

/// The shared block a block-list row points at: `"shared": 7` or `"7"`.
pub fn shared_ref(row: &Value) -> Option<i64> {
    match row.get("shared")? {
        Value::Number(n) => n.as_i64(),
        Value::String(s) if !s.is_empty() && s.len() <= 18 && s.bytes().all(|b| b.is_ascii_digit()) => s.parse().ok(),
        _ => None,
    }
}

/// The distinct shared refs in a block list, in order.
pub fn shared_refs(content: Option<&Value>) -> Vec<i64> {
    let mut refs = Vec::new();
    for row in content.and_then(Value::as_array).into_iter().flatten() {
        if let Some(id) = shared_ref(row).filter(|id| !refs.contains(id)) {
            refs.push(id);
        }
    }
    refs
}

/// A `tbtop_user_profiles` row: a host user who may use the cms admin.
#[derive(Clone, Debug, Default, Deserialize, Serialize, PartialEq)]
pub struct ProfileRow {
    /// The host user's id, as a string (an integer or a uuid).
    pub user_id: String,
    /// The first admin: never revoked.
    pub is_owner: bool,
    pub locale: Option<String>,
    pub display_name: Option<String>,
}
