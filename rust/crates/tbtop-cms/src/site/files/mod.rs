//! The site's files: `robots.txt`, `sitemap.xml` and its chunks, `llms.txt`. In PHP they
//! are routes of their own; here the site route answers them before looking a page up.

mod robots;
mod sitemap;

use super::answer::{Answer, TextAnswer};
use super::{Discovery, Site, SiteError};
use crate::locale::Locales;

impl Site {
    /// The file at `path` (the request path as sent, locale prefix included), if it is one.
    pub(super) async fn site_file(
        &self,
        path: &str,
        locales: &Locales,
        discovery: &Discovery,
        now: i64,
    ) -> Result<Option<Answer>, SiteError> {
        let path = path.trim_matches('/');
        if path == "robots.txt" {
            return Ok(Some(text("text/plain; charset=utf-8", self.robots_txt(discovery))));
        }
        if !discovery.indexing {
            return Ok(None);
        }
        if path == "sitemap.xml" {
            return Ok(Some(text("application/xml", self.sitemap_index(now).await?)));
        }
        if let Some(chunk) = sitemap::chunk_number(path) {
            return Ok(self.sitemap_chunk(chunk, locales, now).await?.map(|xml| text("application/xml", xml)));
        }
        Ok(None)
    }
}

fn text(content_type: &'static str, body: String) -> Answer {
    Answer::Text(TextAnswer { content_type, body, headers: Vec::new() })
}
