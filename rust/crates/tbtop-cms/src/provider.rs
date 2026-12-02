//! `CmsServiceProvider`: discovers blocks, page types and layouts, binds the [`Site`] and
//! serves the public pages from the web fallback route.

use std::sync::Arc;

use laravel::container::{Inject, Registrar};
use laravel::foundation::ServiceProvider;
use laravel::http::header::HeaderName;
use laravel::http::{HeaderMap, HeaderValue, Request, Response, StatusCode};
use serde_json::json;

use crate::registry::{Discover, Registries};
use crate::site::{Site, SiteConfig, SiteError};
use crate::store::ContentStore;
use crate::store::sql::SqlStore;

pub struct CmsServiceProvider {
    site: Site,
}

impl CmsServiceProvider {
    /// Collects every `#[block]`, `#[page_type]` and `#[layout]` linked into the binary.
    /// Panics on a duplicate kind or key, as PHP throws on boot.
    pub fn new(config: SiteConfig) -> Self {
        Self::with_store(config, Arc::new(SqlStore), &Discover::All)
    }

    pub fn with_store(config: SiteConfig, store: Arc<dyn ContentStore>, discover: &Discover) -> Self {
        let registries = Registries::default();
        if let Err(e) = registries.discover(discover) {
            panic!("tbtop-cms: {e}");
        }
        Self { site: Site { registries: Arc::new(registries), store, config } }
    }

    /// The registries, to add entries at runtime before the app runs.
    pub fn registries(&self) -> &Registries {
        &self.site.registries
    }
}

impl ServiceProvider for CmsServiceProvider {
    fn register(&self, app: &mut Registrar) {
        app.migrations().add(laravel::db::migrations!("database/migrations"));
        let site = self.site.clone();
        app.singleton(move |_| {
            let site = site.clone();
            async move { Ok(site) }
        });
        app.routing().web(|route| {
            route.fallback(page);
        });
    }
}

/// `GET /{path}`: the page as an Inertia response (`X-Inertia`) or the HTML shell.
pub async fn page(site: Inject<Site>, request: Request) -> Response {
    let uri = match request.uri().query() {
        Some(q) => format!("{}?{q}", request.path()),
        None => request.path().to_string(),
    };
    let now = laravel::now().timestamp().as_second();
    match site.page(&uri, now).await {
        Ok(answer) => {
            let object = json!({
                "component": answer.component,
                "props": answer.props,
                "url": answer.url,
                "version": "",
                "sharedProps": ["cms", "errors"],
            });
            let mut headers = HeaderMap::new();
            headers.insert(HeaderName::from_static("vary"), HeaderValue::from_static("X-Inertia"));
            if let Some(link) = answer.link.and_then(|l| HeaderValue::from_str(&l).ok()) {
                headers.insert(HeaderName::from_static("link"), link);
            }
            if request.header("x-inertia").is_some() {
                headers.insert(HeaderName::from_static("x-inertia"), HeaderValue::from_static("true"));
                headers.insert(HeaderName::from_static("content-type"), HeaderValue::from_static("application/json"));
                return Response::new((StatusCode::OK, headers, object.to_string()));
            }
            headers
                .insert(HeaderName::from_static("content-type"), HeaderValue::from_static("text/html; charset=utf-8"));
            let payload = object.to_string().replace('<', "\\u003c");
            let html = format!(
                "<!DOCTYPE html><html><head><meta charset=\"utf-8\"></head><body>\
                 <script data-page=\"app\" type=\"application/json\">{payload}</script><div id=\"app\"></div></body></html>"
            );
            Response::new((StatusCode::OK, headers, html))
        }
        Err(SiteError::NotFound) => Response::new((StatusCode::NOT_FOUND, "Not Found")),
        Err(e) => {
            tracing::error!(error = %e, "cms page failed");
            Response::new((StatusCode::INTERNAL_SERVER_ERROR, "Server Error"))
        }
    }
}
