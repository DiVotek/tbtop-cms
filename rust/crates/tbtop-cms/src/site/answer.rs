//! What the site route answers: an Inertia page, a redirect or a text file.

use serde_json::{Map, Value};

use crate::store::NotFoundHit;

/// The parts of a request the site reads.
#[derive(Clone, Debug, Default)]
pub struct SiteRequest {
    /// Path and query, as requested (`/blog?page=2`).
    pub uri: String,
    /// The `Accept` header.
    pub accept: Option<String>,
    /// Whether the `X-Inertia` header is set.
    pub inertia: bool,
    /// The `Referer` and `User-Agent` headers, for the 404 log.
    pub referer: Option<String>,
    pub user_agent: Option<String>,
}

impl SiteRequest {
    pub fn get(uri: impl Into<String>) -> Self {
        Self { uri: uri.into(), ..Self::default() }
    }

    pub fn path(&self) -> &str {
        self.uri.split('?').next().unwrap_or("")
    }

    pub fn query(&self) -> Option<&str> {
        self.uri.split_once('?').map(|(_, q)| q).filter(|q| !q.is_empty())
    }
}

#[derive(Debug)]
pub enum Answer {
    Page(PageAnswer),
    Redirect { location: String, status: u16 },
    Text(TextAnswer),
}

/// What the Inertia page object carries, and the response around it.
#[derive(Debug)]
pub struct PageAnswer {
    pub component: String,
    pub url: String,
    pub props: Map<String, Value>,
    pub status: u16,
    pub headers: Vec<(&'static str, String)>,
    /// A path no page or redirect answers: what the 404 log records
    /// ([`Site::record_not_found`](crate::site::Site::record_not_found)) after the response.
    pub miss: Option<NotFoundHit>,
}

/// A plain-text answer: markdown, XML, robots.txt, llms.txt.
#[derive(Debug)]
pub struct TextAnswer {
    pub content_type: &'static str,
    pub body: String,
    pub headers: Vec<(&'static str, String)>,
}

impl Answer {
    /// The answer's status code.
    pub fn status(&self) -> u16 {
        match self {
            Answer::Page(page) => page.status,
            Answer::Redirect { status, .. } => *status,
            Answer::Text(_) => 200,
        }
    }

    /// A response header, by its lower-case name.
    pub fn header(&self, name: &str) -> Option<&str> {
        let headers = match self {
            Answer::Page(page) => &page.headers,
            Answer::Text(text) => &text.headers,
            Answer::Redirect { location, .. } => return (name == "location").then_some(location.as_str()),
        };
        headers.iter().find(|(key, _)| *key == name).map(|(_, value)| value.as_str())
    }
}
