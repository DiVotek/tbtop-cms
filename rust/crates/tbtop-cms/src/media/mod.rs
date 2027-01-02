//! Media from tbtop/admin's library (`tbtop_media`): a stored id → its URL, or what an
//! `<img>` needs. A port of PHP `MediaUrlResolver`, `MediaSrcset` and the `media` rule of
//! `FormResolver`.
//!
//! A URL is the disk's base (`SiteConfig::media_disks`, `public` → `/storage` by default)
//! plus the row's path: root-relative for a local disk, as PHP `UploadUrl` gives it. SEO,
//! JSON-LD and the sitemap make it absolute.

mod field;

use serde::Serialize;
use serde_json::Value;

pub use field::Media;

use crate::site::Site;
use crate::store::MediaRow;

/// One media item as SEO reads it: `og:image` and its `:alt`, `:type`, `:width`, `:height`.
#[derive(Clone, Debug, PartialEq, Serialize)]
pub struct MediaDetails {
    pub url: String,
    pub alt: Option<String>,
    pub mime: String,
    pub width: Option<i64>,
    pub height: Option<i64>,
}

/// One media item as an `<img>`: the original as `src`, a `srcset` of its proportional
/// variants plus the original's own width (`None` when there is none to offer).
#[derive(Clone, Debug, PartialEq, Serialize)]
pub struct MediaImage {
    pub src: String,
    pub srcset: Option<String>,
    pub width: Option<i64>,
    pub height: Option<i64>,
    pub alt: Option<String>,
}

/// A stored media reference: a positive id, as a number or a digit string.
pub fn media_id(value: &Value) -> Option<i64> {
    let id = match value {
        Value::Number(n) => n.as_i64(),
        Value::String(s) if !s.is_empty() && s.len() <= 18 && s.bytes().all(|b| b.is_ascii_digit()) => s.parse().ok(),
        _ => None,
    };
    id.filter(|id| *id > 0)
}

impl Site {
    /// The URL of a file on `disk`; `None` for a disk the site has no base for.
    pub fn file_url(&self, disk: &str, path: &str) -> Option<String> {
        let Some((_, base)) = self.config.media_disks.iter().find(|(name, _)| name == disk) else {
            tracing::warn!(disk, "cms.media_disk_unknown");
            return None;
        };
        Some(format!("{}/{}", base.trim_end_matches('/'), path.trim_start_matches('/')))
    }

    /// The row's URL; `None` for a row with no path (it would be a bare directory URL).
    pub fn media_url(&self, row: &MediaRow) -> Option<String> {
        if row.path.trim().is_empty() {
            return None;
        }
        self.file_url(&row.disk, &row.path)
    }

    pub fn media_details(&self, row: &MediaRow) -> Option<MediaDetails> {
        Some(MediaDetails {
            url: self.media_url(row)?,
            alt: row.alt.clone(),
            mime: row.mime.clone(),
            width: row.width,
            height: row.height,
        })
    }

    pub fn media_image(&self, row: &MediaRow) -> Option<MediaImage> {
        let src = self.media_url(row)?;
        Some(MediaImage {
            srcset: self.srcset(row, &src),
            src,
            width: row.width,
            height: row.height,
            alt: row.alt.clone(),
        })
    }

    /// The variants that are the same picture, only smaller, by width, then the original.
    /// tbtop/admin resizes "fit inside" and rounds each side, so the ratio may drift by
    /// half a pixel a side; a crop to another ratio is left out.
    fn srcset(&self, row: &MediaRow, src: &str) -> Option<String> {
        let (width, height) = (row.width.filter(|w| *w >= 1)?, row.height.filter(|h| *h >= 1)?);
        let mut candidates: Vec<(i64, String)> = Vec::new();
        for variant in row.sizes.as_ref().and_then(Value::as_object).into_iter().flat_map(|m| m.values()) {
            let path = variant.get("path").and_then(Value::as_str).filter(|p| !p.trim().is_empty());
            let w = variant.get("width").and_then(Value::as_i64);
            let h = variant.get("height").and_then(Value::as_i64);
            let (Some(path), Some(w), Some(h)) = (path, w, h) else { continue };
            if w < 1 || w >= width || (h * width - w * height).abs() > width.max(height) {
                continue;
            }
            if candidates.iter().any(|(seen, _)| *seen == w) {
                continue;
            }
            if let Some(url) = self.file_url(&row.disk, path) {
                candidates.push((w, url));
            }
        }
        if candidates.is_empty() {
            return None;
        }
        candidates.sort_by_key(|(w, _)| *w);
        candidates.push((width, src.to_string()));
        Some(candidates.iter().map(|(w, url)| format!("{url} {w}w")).collect::<Vec<_>>().join(", "))
    }

    /// The rows among `ids`, logged and empty when the store fails (as a broken image).
    pub(crate) async fn media_rows(&self, ids: &[i64]) -> Vec<MediaRow> {
        if ids.is_empty() {
            return Vec::new();
        }
        self.store.media(ids).await.unwrap_or_else(|e| {
            tracing::warn!(error = %e, "cms.media_lookup_failed");
            Vec::new()
        })
    }

    /// An absolute URL for what reads it away from the page (og:image, JSON-LD, the
    /// sitemap); an already absolute one (an external disk) is kept.
    pub(crate) fn absolute_media_url(&self, url: &str) -> String {
        if url.starts_with("http://") || url.starts_with("https://") {
            return url.to_string();
        }
        self.absolute(&format!("/{}", url.trim_start_matches('/')))
    }

    /// One media row by a stored reference (`"12"` or `12`).
    pub(crate) async fn media_row(&self, value: &Value) -> Option<MediaRow> {
        let id = media_id(value)?;
        self.media_rows(&[id]).await.into_iter().next()
    }
}
