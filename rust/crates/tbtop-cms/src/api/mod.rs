//! The pages API under `/api/cms/v1`: a token reads and writes the pages its abilities name.
//! A port of PHP `Tbtop\Cms\Api`.
//!
//! | Route | Ability |
//! |---|---|
//! | `GET token` | any |
//! | `GET pages`, `GET pages/{id}`, `GET types/{type}/fields`, `GET locales` | `pages:read` |
//! | `POST pages` | `pages:create` |
//! | `PATCH pages/{id}` | `pages:update` |
//! | `POST pages/{id}/publish` | `pages:publish` |
//! | `DELETE pages/{id}` | `pages:delete` |
//! | `GET not-found` | `notfound:read` |
//! | `POST not-found/{id}/ignore`, `POST not-found/{id}/unignore` | `notfound:write` |
//! | `GET redirects` | `redirects:read` |
//! | `POST redirects`, `DELETE redirects/{id}` (one this token made) | `redirects:write` |
//!
//! Every write action on pages also takes `pages:write`; the site abilities are named one by
//! one. The host mounts the one handler in its `api`
//! routes (prefixed `/api`), with a throttle as PHP does (`tbtop-cms.api.throttle`, 60 a
//! minute):
//!
//! ```ignore
//! .with_routing(|routing, _| {
//!     routing.api(|route| {
//!         route.any("/cms/v1/{*path}", tbtop_cms::api::handle).middleware(Throttle::per_minute(60));
//!     });
//! })
//! ```
//!
//! `cms:api-token --parents=10` issues a token ([`api_token`]).
//!
//! Not ported yet: media upload, and the token's user: the port has no users, so a token is not tied to
//! a CMS admin, and revisions, the audit log and `created_by` are not written.

mod command;
mod fields;
mod handler;
mod locales;
mod pages;
mod resource;
mod scope;
mod site_log;
mod slugs;
mod token;
mod validate;

use serde_json::{Map, Value, json};

pub use command::api_token;
pub use fields::{ApiField, TypeFields};
pub use handler::handle;
pub use locales::ApiLocales;
pub use scope::{FieldGroup, LEGACY_WRITE, SiteAbility, TokenAction, TokenScope};
pub use token::ApiToken;
pub use validate::{Errors, HTML_TAGS, restricted_html};

use crate::site::{Site, SiteError};

/// The path every route sits under.
pub const PREFIX: &str = "/api/cms/v1";

/// One API call: the method, the path under [`PREFIX`], the bearer and the input (the query
/// and the JSON body together, as Laravel's `$request->all()`).
#[derive(Clone, Debug, Default)]
pub struct ApiRequest {
    pub method: String,
    pub path: String,
    pub bearer: Option<String>,
    pub input: Map<String, Value>,
}

/// The status and JSON body to send; no body for `204`.
#[derive(Clone, Debug, PartialEq)]
pub struct ApiAnswer {
    pub status: u16,
    pub body: Option<Value>,
}

impl ApiAnswer {
    pub fn json(status: u16, body: Value) -> Self {
        Self { status, body: Some(body) }
    }

    pub fn message(status: u16, message: &str) -> Self {
        Self::json(status, json!({ "message": message }))
    }

    pub fn invalid(errors: &Errors) -> Self {
        Self::json(422, errors.body())
    }

    pub fn no_content() -> Self {
        Self { status: 204, body: None }
    }
}

/// The routes, matched on the method and the path segments.
enum Route<'a> {
    Token,
    Locales,
    Pages,
    Page(&'a str),
    TypeFields(&'a str),
    Create,
    Update(&'a str),
    Publish(&'a str),
    Delete(&'a str),
    NotFound,
    Ignore(&'a str, bool),
    Redirects,
    CreateRedirect,
    DeleteRedirect(&'a str),
}

impl<'a> Route<'a> {
    fn of(method: &str, path: &'a str) -> Option<Self> {
        let segments: Vec<&str> = path.trim_matches('/').split('/').collect();
        let numeric = |s: &str| !s.is_empty() && s.bytes().all(|b| b.is_ascii_digit());
        Some(match (method, segments.as_slice()) {
            ("GET" | "HEAD", ["token"]) => Self::Token,
            ("GET" | "HEAD", ["locales"]) => Self::Locales,
            ("GET" | "HEAD", ["pages"]) => Self::Pages,
            ("GET" | "HEAD", ["pages", id]) if numeric(id) => Self::Page(id),
            ("GET" | "HEAD", ["types", key, "fields"]) => Self::TypeFields(key),
            ("POST", ["pages"]) => Self::Create,
            ("PATCH", ["pages", id]) if numeric(id) => Self::Update(id),
            ("POST", ["pages", id, "publish"]) if numeric(id) => Self::Publish(id),
            ("DELETE", ["pages", id]) if numeric(id) => Self::Delete(id),
            ("GET" | "HEAD", ["not-found"]) => Self::NotFound,
            ("POST", ["not-found", id, "ignore"]) if numeric(id) => Self::Ignore(id, true),
            ("POST", ["not-found", id, "unignore"]) if numeric(id) => Self::Ignore(id, false),
            ("GET" | "HEAD", ["redirects"]) => Self::Redirects,
            ("POST", ["redirects"]) => Self::CreateRedirect,
            ("DELETE", ["redirects", id]) if numeric(id) => Self::DeleteRedirect(id),
            _ => return None,
        })
    }

    /// The action the route needs; `None` for one any token may call.
    fn action(&self) -> Option<TokenAction> {
        Some(match self {
            Self::Token
            | Self::NotFound
            | Self::Ignore(..)
            | Self::Redirects
            | Self::CreateRedirect
            | Self::DeleteRedirect(_) => return None,
            Self::Locales | Self::Pages | Self::Page(_) | Self::TypeFields(_) => TokenAction::Read,
            Self::Create => TokenAction::Create,
            Self::Update(_) => TokenAction::Update,
            Self::Publish(_) => TokenAction::Publish,
            Self::Delete(_) => TokenAction::Delete,
        })
    }

    /// The site ability the route needs, for the 404 log and redirects.
    fn site_ability(&self) -> Option<SiteAbility> {
        Some(match self {
            Self::NotFound => SiteAbility::NotFoundRead,
            Self::Ignore(..) => SiteAbility::NotFoundWrite,
            Self::Redirects => SiteAbility::RedirectsRead,
            Self::CreateRedirect | Self::DeleteRedirect(_) => SiteAbility::RedirectsWrite,
            _ => return None,
        })
    }
}

impl Site {
    /// Answers one API call at `now` (Unix seconds).
    pub async fn api(&self, request: &ApiRequest, now: i64) -> Result<ApiAnswer, SiteError> {
        let Some(route) = Route::of(&request.method.to_ascii_uppercase(), &request.path) else {
            return Ok(ApiAnswer::message(404, &format!("The route {} could not be found.", request.path)));
        };
        let token = match request.bearer.as_deref() {
            Some(bearer) => self.api_token(bearer, now).await?,
            None => None,
        };
        let Some(token) = token else { return Ok(ApiAnswer::message(401, "Unauthenticated.")) };
        if route.action().is_some_and(|action| !token.scope.can(action)) {
            return Ok(ApiAnswer::message(403, "Invalid ability provided."));
        }
        if route.site_ability().is_some_and(|ability| !token.scope.can_site(ability)) {
            return Ok(ApiAnswer::message(403, "This token lacks the ability this endpoint needs."));
        }
        let input = &request.input;
        let site = site_log::SiteCall { site: self, token: &token, now };
        match route {
            Route::NotFound => return site.not_found(input).await,
            Route::Ignore(id, ignored) => return site.set_ignored(id, ignored).await,
            Route::Redirects => return site.redirects(input).await,
            Route::CreateRedirect => return site.create_redirect(input).await,
            Route::DeleteRedirect(id) => return site.delete_redirect(id).await,
            _ => {}
        }
        let call = pages::Call::new(self, &token, now).await?;
        match route {
            Route::Token => Ok(call.token()),
            Route::Locales => Ok(call.locales()),
            Route::Pages => call.index(input).await,
            Route::Page(id) => call.show(id).await,
            Route::TypeFields(key) => Ok(call.type_fields(key)),
            Route::Create => call.create(input).await,
            Route::Update(id) => call.update(id, input).await,
            Route::Publish(id) => call.publish(id, input).await,
            Route::Delete(id) => call.delete(id).await,
            _ => unreachable!("site routes answered above"),
        }
    }
}
