//! The site's 404 log and redirects through the API: `GET not-found`, `POST
//! not-found/{id}/ignore|unignore`, `GET redirects`, `POST redirects`, `DELETE
//! redirects/{id}`. A port of PHP `NotFoundController` and `RedirectsController` (no CMS
//! role check: the port has no users).

use serde_json::{Map, Value, json};

use super::resource::iso;
use super::validate::{
    Errors, as_integer, invalid_choice, is_missing, not_integer, not_string, required, unknown_keys,
};
use super::{ApiAnswer, ApiLocales, ApiToken};
use crate::redirects::{RedirectError, RedirectInput, is_external, normalize};
use crate::site::{Site, SiteError};
use crate::store::{NotFoundFilter, NotFoundRow, RedirectRow};

const PER_PAGE: i64 = 50;

type Answer = Result<ApiAnswer, SiteError>;

pub(super) struct SiteCall<'a> {
    pub(super) site: &'a Site,
    pub(super) token: &'a ApiToken,
    pub(super) now: i64,
}

/// `per_page` (1 to 100, else `default`), into `errors` when wrong.
fn per_page(input: &Map<String, Value>, errors: &mut Errors) -> i64 {
    let Some(value) = input.get("per_page") else { return PER_PAGE };
    match as_integer(value) {
        None => errors.add("per_page", not_integer("per_page")),
        Some(n) if n < 1 => errors.add("per_page", "The per page field must be at least 1."),
        Some(n) if n > 100 => errors.add("per_page", "The per page field must not be greater than 100."),
        Some(n) => return n,
    }
    PER_PAGE
}

fn page_number(input: &Map<String, Value>) -> i64 {
    input.get("page").and_then(as_integer).filter(|n| *n >= 1).unwrap_or(1)
}

fn meta(page: i64, per_page: i64, total: u64) -> Value {
    let last = ((total as i64 + per_page - 1) / per_page).max(1);
    json!({ "current_page": page, "last_page": last, "per_page": per_page, "total": total })
}

/// Laravel's `boolean` rule: true, false, 1, 0, "1", "0".
fn as_bool(value: &Value) -> Option<bool> {
    match value {
        Value::Bool(b) => Some(*b),
        Value::Number(n) => match n.as_i64() {
            Some(1) => Some(true),
            Some(0) => Some(false),
            _ => None,
        },
        Value::String(s) => match s.as_str() {
            "1" | "true" => Some(true),
            "0" | "false" => Some(false),
            _ => None,
        },
        _ => None,
    }
}

/// A date or a date-time, as Unix seconds (midnight UTC for a bare date).
fn as_date(text: &str) -> Option<i64> {
    let text = text.trim();
    if let Ok(at) = chrono::DateTime::parse_from_rfc3339(text) {
        return Some(at.timestamp());
    }
    if let Ok(at) = chrono::NaiveDateTime::parse_from_str(text, "%Y-%m-%d %H:%M:%S") {
        return Some(at.and_utc().timestamp());
    }
    chrono::NaiveDate::parse_from_str(text, "%Y-%m-%d")
        .ok()
        .map(|d| d.and_time(chrono::NaiveTime::MIN).and_utc().timestamp())
}

fn hit_json(hit: &NotFoundRow) -> Value {
    json!({
        "id": hit.id,
        "locale": hit.locale,
        "path": hit.path,
        "hits": hit.hits,
        "last_referer": hit.last_referer,
        "last_user_agent": hit.last_user_agent,
        "first_seen_at": iso(Some(hit.first_seen_at)),
        "last_seen_at": iso(Some(hit.last_seen_at)),
        "is_ignored": hit.is_ignored,
        "has_redirect": hit.has_redirect,
    })
}

fn no_such() -> ApiAnswer {
    ApiAnswer::message(404, "No such page.")
}

impl SiteCall<'_> {
    /// `GET not-found`: `state` (active, ignored, all), `min_hits`, `since`, `locale`,
    /// `has_redirect`, `per_page`.
    pub(super) async fn not_found(&self, input: &Map<String, Value>) -> Answer {
        let mut errors = Errors::default();
        let mut filter = NotFoundFilter { ignored: Some(false), ..NotFoundFilter::default() };
        match input.get("state").map(|v| v.as_str()) {
            None | Some(Some("active")) => {}
            Some(Some("ignored")) => filter.ignored = Some(true),
            Some(Some("all")) => filter.ignored = None,
            Some(_) => errors.add("state", invalid_choice("state")),
        }
        if let Some(value) = input.get("min_hits") {
            match as_integer(value) {
                None => errors.add("min_hits", not_integer("min_hits")),
                Some(n) if n < 1 => errors.add("min_hits", "The min hits field must be at least 1."),
                Some(n) => filter.min_hits = Some(n),
            }
        }
        if let Some(value) = input.get("since") {
            match value.as_str().and_then(as_date) {
                Some(at) => filter.since = Some(at),
                None => errors.add("since", "The since field must be a valid date."),
            }
        }
        if let Some(value) = input.get("locale") {
            match value.as_str() {
                None => errors.add("locale", not_string("locale")),
                Some(l) if l.chars().count() > 5 => {
                    errors.add("locale", "The locale field must not be greater than 5 characters.")
                }
                Some(l) => filter.locale = Some(l.to_string()),
            }
        }
        if let Some(value) = input.get("has_redirect") {
            match as_bool(value) {
                Some(b) => filter.has_redirect = Some(b),
                None => errors.add("has_redirect", "The has redirect field must be true or false."),
            }
        }
        let per_page = per_page(input, &mut errors);
        if !errors.is_empty() {
            return Ok(ApiAnswer::invalid(&errors));
        }
        let page = page_number(input);
        filter.offset = ((page - 1) * per_page) as u64;
        filter.limit = per_page as u64;
        let (rows, total) = self.site.store.not_found_hits(&filter).await?;
        Ok(ApiAnswer::json(
            200,
            json!({ "data": rows.iter().map(hit_json).collect::<Vec<_>>(), "meta": meta(page, per_page, total) }),
        ))
    }

    /// `POST not-found/{id}/ignore` and `.../unignore`.
    pub(super) async fn set_ignored(&self, id: &str, ignored: bool) -> Answer {
        let Some(id) = id.parse().ok() else { return Ok(no_such()) };
        if self.site.store.not_found_hit(id).await?.is_none() {
            return Ok(no_such());
        }
        self.site.store.set_not_found_ignored(&[id], ignored).await?;
        let hit = self.site.store.not_found_hit(id).await?;
        Ok(hit.map_or_else(no_such, |hit| ApiAnswer::json(200, hit_json(&hit))))
    }

    fn redirect_json(&self, redirect: &RedirectRow) -> Value {
        json!({
            "id": redirect.id,
            "locale": redirect.locale,
            "from_path": redirect.from_path,
            "to_path": redirect.to_path,
            "status_code": redirect.status_code,
            "is_auto": redirect.is_auto,
            "is_own": redirect.created_via_token_id == Some(self.token.row.id),
            "created_at": iso(redirect.created_at),
        })
    }

    /// `GET redirects`: newest first, `locale` and `per_page`.
    pub(super) async fn redirects(&self, input: &Map<String, Value>) -> Answer {
        let mut errors = Errors::default();
        let locale = match input.get("locale") {
            None | Some(Value::Null) => None,
            Some(Value::String(l)) if l.chars().count() > 5 => {
                errors.add("locale", "The locale field must not be greater than 5 characters.");
                None
            }
            Some(Value::String(l)) => Some(l.clone()).filter(|l| !l.is_empty()),
            Some(_) => {
                errors.add("locale", not_string("locale"));
                None
            }
        };
        let per_page = per_page(input, &mut errors);
        if !errors.is_empty() {
            return Ok(ApiAnswer::invalid(&errors));
        }
        let page = page_number(input);
        let offset = ((page - 1) * per_page) as u64;
        let (rows, total) = self.site.store.redirects_page(locale.as_deref(), offset, per_page as u64).await?;
        let data: Vec<Value> = rows.iter().map(|r| self.redirect_json(r)).collect();
        Ok(ApiAnswer::json(200, json!({ "data": data, "meta": meta(page, per_page, total) })))
    }

    /// `POST redirects`: `{from_path, to_path, locale, status_code?}` to a published page of
    /// the site in that locale; the 404 row of that path is ignored.
    pub(super) async fn create_redirect(&self, input: &Map<String, Value>) -> Answer {
        let mut errors = Errors::default();
        unknown_keys(input, &["from_path", "to_path", "locale", "status_code"], &mut errors);
        let text = |key: &str, max: usize, errors: &mut Errors| -> Option<String> {
            let value = input.get(key);
            if is_missing(value) {
                errors.add(key, required(key));
                return None;
            }
            match value.and_then(Value::as_str) {
                None => {
                    errors.add(key, not_string(key));
                    None
                }
                Some(s) if s.chars().count() > max => {
                    errors.add(
                        key,
                        format!("The {} field must not be greater than {max} characters.", key.replace('_', " ")),
                    );
                    None
                }
                Some(s) => Some(s.to_string()),
            }
        };
        let from = text("from_path", 600, &mut errors);
        let to = text("to_path", 2048, &mut errors);
        let locale = text("locale", usize::MAX, &mut errors);
        let locales = ApiLocales::new(&self.site.store.languages().await?);
        let locale = locale.filter(|l| {
            let known = locales.writable.contains(l);
            if !known {
                errors.add("locale", invalid_choice("locale"));
            }
            known
        });
        let status = match input.get("status_code") {
            None => 301,
            Some(value) => match as_integer(value) {
                Some(n) => u16::try_from(n).unwrap_or(0),
                None => {
                    errors.add("status_code", not_integer("status_code"));
                    301
                }
            },
        };
        if let (Some(to), Some(locale)) = (&to, &locale)
            && !self.is_published_page(to, locale).await?
        {
            errors.add(
                "to_path",
                "The target must be the path of a published page of this site with an address in this locale.",
            );
        }
        let (Some(from), Some(to), Some(locale)) = (from, to, locale) else {
            return Ok(ApiAnswer::invalid(&errors));
        };
        if !errors.is_empty() {
            return Ok(ApiAnswer::invalid(&errors));
        }
        let redirect = RedirectInput { locale: Some(locale.clone()), from, to, status };
        let id = match self.site.save_redirect(&redirect, None, self.now).await {
            Ok(id) => id,
            Err(RedirectError::Invalid { field, message }) => {
                let mut errors = Errors::default();
                errors.add(field, message);
                return Ok(ApiAnswer::invalid(&errors));
            }
            Err(RedirectError::Store(e)) => return Err(e.into()),
        };
        self.site.store.set_redirect_token(id, self.token.row.id).await?;
        let saved = self.site.store.redirect_by_id(id).await?.unwrap_or_default();
        self.site.store.ignore_not_found_path(&locale, &saved.from_path).await?;
        Ok(ApiAnswer::json(201, self.redirect_json(&saved)))
    }

    async fn is_published_page(&self, target: &str, locale: &str) -> Result<bool, SiteError> {
        let target = target.trim();
        if is_external(target) {
            return Ok(false);
        }
        let Some(id) = self.site.store.page_id_by_path(locale, &normalize(target)).await? else { return Ok(false) };
        let page = self.site.store.page(id).await?;
        Ok(page
            .is_some_and(|p| p.is_live(self.now) && !p.system_key.as_deref().is_some_and(|k| k.starts_with("error_"))))
    }

    /// `DELETE redirects/{id}`: only a redirect this token created.
    pub(super) async fn delete_redirect(&self, id: &str) -> Answer {
        let Some(id) = id.parse().ok() else { return Ok(no_such()) };
        let Some(redirect) = self.site.store.redirect_by_id(id).await? else { return Ok(no_such()) };
        if redirect.created_via_token_id != Some(self.token.row.id) {
            return Ok(ApiAnswer::message(
                403,
                "A redirect made in the admin, by another token or on its own cannot be deleted through this token.",
            ));
        }
        self.site.store.delete_redirect(id).await?;
        Ok(ApiAnswer::no_content())
    }
}
