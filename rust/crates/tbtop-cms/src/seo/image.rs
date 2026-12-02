//! The og:image cascade: the page's `seo.og_image`, else its `image`, else the site's
//! `seo.default_og_image`. A port of PHP `SchemaContextFactory::ogImageDetails`.

use serde_json::{Map, Value};

use super::own::seo_value;
use crate::media::media_id;
use crate::site::Site;
use crate::store::PageRow;

/// The image og:image publishes, its URL absolute. `alt` is never blank, `mime` is an
/// `image/*` type, and the size comes as a pair or not at all.
#[derive(Clone, Debug, Default, PartialEq)]
pub(crate) struct OgImage {
    pub url: String,
    pub alt: Option<String>,
    pub mime: Option<String>,
    pub width: Option<i64>,
    pub height: Option<i64>,
}

/// The media reference the page names itself: the `seo.og_image` override, else `image`.
/// A broken id still counts: the editor made a choice, and the site default does not
/// replace it.
pub(crate) fn own_reference(page: &PageRow) -> Option<Value> {
    let named = |v: &str| !v.is_empty();
    if let Some(over) = seo_value(page, "og_image").and_then(Value::as_str).filter(|v| named(v)) {
        return Some(Value::String(over.to_string()));
    }
    page.image.as_deref().filter(|v| named(v)).map(|v| Value::String(v.to_string()))
}

/// The page's og:image with the site default as the fallback.
pub(crate) async fn og_image(site: &Site, page: &PageRow, settings: &Map<String, Value>) -> Option<OgImage> {
    let reference = match own_reference(page) {
        Some(own) => own,
        None => settings.get("seo.default_og_image").filter(|v| media_id(v).is_some())?.clone(),
    };
    details(site, &reference).await
}

async fn details(site: &Site, reference: &Value) -> Option<OgImage> {
    let row = site.media_row(reference).await?;
    let details = site.media_details(&row)?;
    let sized = details.width.is_some_and(|w| w > 0) && details.height.is_some_and(|h| h > 0);
    Some(OgImage {
        url: site.absolute_media_url(&details.url),
        alt: details.alt.filter(|a| !a.is_empty()),
        mime: details.mime.starts_with("image/").then_some(details.mime),
        width: details.width.filter(|_| sized),
        height: details.height.filter(|_| sized),
    })
}
