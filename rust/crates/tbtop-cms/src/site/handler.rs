//! The site route: `GET /{path}` → the page through the host's Inertia middleware.

use laravel::container::Inject;
use laravel::http::{IntoResponse, Redirect, Request, Response};
use laravel::inertia;
use laravel::task;

use super::{Answer, Site, SiteRequest};

/// Answers a site path; route the host's fallback here, inside its Inertia middleware group,
/// so the host's root view and shared props apply.
pub async fn show(site: Inject<Site>, request: Request) -> laravel::Result<Response> {
    let uri = match request.uri().query() {
        Some(query) => format!("{}?{query}", request.path()),
        None => request.path().to_string(),
    };
    let site_request = SiteRequest {
        uri,
        accept: request.header("accept").map(str::to_string),
        inertia: request.header("x-inertia").is_some(),
        referer: request.header("referer").map(str::to_string),
        user_agent: request.header("user-agent").map(str::to_string),
    };
    let now = laravel::now().timestamp().as_second();
    let answer = site.answer(&site_request, now).await.map_err(|e| laravel::Error::msg(e.to_string()))?;
    Ok(match answer {
        Answer::Page(mut page) => {
            if let Some(miss) = page.miss.take() {
                let site = Site::clone(&site);
                task::background(async move {
                    let now = laravel::now().timestamp().as_second();
                    site.record_not_found(&miss, now).await.map_err(|e| laravel::Error::msg(e.to_string()))
                })?;
            }
            // The Inertia middleware owns `errors`.
            page.props.remove("errors");
            inertia::render(page.component, page.props)
                .with_status(page.status)
                .with_headers(page.headers)
                .into_response()
        }
        Answer::Redirect { location, status } => Redirect::to(location).status(status).into_response(),
        Answer::Text(text) => {
            text.body.with_headers(std::iter::once(("content-type", text.content_type.to_string())).chain(text.headers))
        }
    })
}
