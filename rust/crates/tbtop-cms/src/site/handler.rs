//! The site route: `GET /{path}` → the page through the host's Inertia middleware.

use laravel::container::Inject;
use laravel::http::{Request, StatusCode};
use laravel::inertia::{self, Page};

use super::{Site, SiteError};

/// Renders a cms page; route the host's fallback here, inside its Inertia middleware group,
/// so the host's root view and shared props apply.
pub async fn show(site: Inject<Site>, request: Request) -> laravel::Result<Page> {
    let uri = match request.uri().query() {
        Some(query) => format!("{}?{query}", request.path()),
        None => request.path().to_string(),
    };
    let now = laravel::now().timestamp().as_second();
    match site.page(&uri, now).await {
        Ok(mut answer) => {
            // The Inertia middleware owns `errors`.
            answer.props.remove("errors");
            Ok(inertia::render(answer.component, answer.props).with_header("link", answer.link))
        }
        Err(SiteError::NotFound) => laravel::abort!(StatusCode::NOT_FOUND),
        Err(SiteError::Store(e)) => Err(laravel::Error::msg(e.to_string())),
    }
}
