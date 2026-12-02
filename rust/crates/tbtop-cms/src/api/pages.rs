//! The routes' work: read the pages a token reaches, create and change them, publish and
//! delete. A port of PHP `PagesController`, `PageApiWriter`, `ApiAccess`, `FieldGroupGate`,
//! `TokenController`, `LocalesController` and `TypeFieldsController`.
//!
//! Every write goes through [`ContentStore`](crate::store::ContentStore) and then the slug
//! writer, as PHP's observers write slugs after a save.

use serde_json::{Map, Value, json};

use super::fields::{CREATE_KEYS, REQUIRED, TypeFields, UPDATE_KEYS, describe, seo_keys};
use super::locales::ApiLocales;
use super::resource::Presenter;
use super::token::ApiToken;
use super::validate::{
    Errors, PageRules, as_integer, invalid_choice, is_missing, not_integer, not_string, required, unknown_keys,
};
use super::{ApiAnswer, FieldGroup};
use crate::richtext;
use crate::site::{Site, SiteError};
use crate::store::PageRow;

const PER_PAGE: i64 = 50;
/// The type v1 creates, and the parent type that takes it.
const ARTICLE: &str = "article";
const CATEGORY: &str = "category";

pub(super) struct Call<'a> {
    site: &'a Site,
    token: &'a ApiToken,
    locales: ApiLocales,
    now: i64,
}

type Answer = Result<ApiAnswer, SiteError>;

fn not_found() -> ApiAnswer {
    ApiAnswer::message(404, "No such page.")
}

fn out_of_scope() -> ApiAnswer {
    ApiAnswer::message(403, "This token may not reach this page.")
}

fn conflict(message: &str) -> ApiAnswer {
    ApiAnswer::message(409, message)
}

impl<'a> Call<'a> {
    pub async fn new(site: &'a Site, token: &'a ApiToken, now: i64) -> Result<Self, SiteError> {
        let locales = ApiLocales::new(&site.store.languages().await?);
        Ok(Self { site, token, locales, now })
    }

    fn present(&self) -> Presenter<'_> {
        Presenter { site: self.site, locales: &self.locales, now: self.now }
    }

    async fn page_json(&self, page: &PageRow) -> Result<Value, SiteError> {
        let slugs = self.site.store.slugs(&[page.id]).await?;
        let fields = TypeFields::of(&self.site.registries, &page.page_type);
        Ok(self.present().page(page, &slugs, &fields))
    }

    /// `GET /token`: what the calling token reaches. Empty `fields` means every field.
    pub fn token(&self) -> ApiAnswer {
        let scope = &self.token.scope;
        ApiAnswer::json(
            200,
            json!({
                "pages": scope.page_ids,
                "trees": scope.tree_ids,
                "parents": scope.parent_ids,
                "types": scope.child_types,
                "actions": scope.actions.iter().map(|a| a.as_str()).collect::<Vec<_>>(),
                "fields": scope.field_groups.iter().map(|g| g.as_str()).collect::<Vec<_>>(),
                "site": scope.site.iter().map(|s| s.as_str()).collect::<Vec<_>>(),
            }),
        )
    }

    /// `GET /locales`: the default locale and the ones the site shows.
    pub fn locales(&self) -> ApiAnswer {
        ApiAnswer::json(200, json!({ "default": self.locales.default, "active": self.locales.active }))
    }

    /// `GET /types/{type}/fields`, for the types the token may create.
    pub fn type_fields(&self, key: &str) -> ApiAnswer {
        if self.site.registries.page_types.get(key).is_none() {
            return ApiAnswer::message(404, "No such page type.");
        }
        let scope = &self.token.scope;
        if !scope.reaches_anything() || !scope.allows_type(key) {
            return out_of_scope();
        }
        ApiAnswer::json(200, describe(&TypeFields::of(&self.site.registries, key)))
    }

    /// `GET /pages`: the pages in reach, by `sort_order` then id, 50 a page.
    pub async fn index(&self, input: &Map<String, Value>) -> Answer {
        let mut errors = Errors::default();
        let integer = |key: &str, errors: &mut Errors| match input.get(key) {
            None => None,
            Some(v) => as_integer(v).or_else(|| {
                errors.add(key, not_integer(key));
                None
            }),
        };
        let parent_id = integer("parent_id", &mut errors);
        let per_page = integer("per_page", &mut errors);
        let page_number = input.get("page").and_then(as_integer).filter(|n| *n >= 1).unwrap_or(1);
        if per_page.is_some_and(|n| n < 1) {
            errors.add("per_page", "The per page field must be at least 1.");
        } else if per_page.is_some_and(|n| n > 100) {
            errors.add("per_page", "The per page field must not be greater than 100.");
        }
        let kind = input.get("type");
        if kind.is_some_and(|v| !v.is_string()) {
            errors.add("type", not_string("type"));
        }
        let status = input.get("status");
        if status.is_some_and(|v| !matches!(v.as_str(), Some("draft" | "published"))) {
            errors.add("status", invalid_choice("status"));
        }
        if !errors.is_empty() {
            return Ok(ApiAnswer::invalid(&errors));
        }

        let mut pages: Vec<PageRow> = self.reachable().await?;
        pages.retain(|p| {
            parent_id.is_none_or(|id| p.parent_id == Some(id))
                && kind.and_then(Value::as_str).is_none_or(|k| p.page_type == k)
                && status.and_then(Value::as_str).is_none_or(|s| p.status == s)
        });
        pages.sort_by_key(|p| (p.sort_order, p.id));
        let per_page = per_page.unwrap_or(PER_PAGE);
        let total = pages.len() as i64;
        let slice: Vec<PageRow> =
            pages.into_iter().skip(((page_number - 1) * per_page) as usize).take(per_page as usize).collect();
        let slugs = self.site.store.slugs(&slice.iter().map(|p| p.id).collect::<Vec<_>>()).await?;
        let mut by_type: Vec<(String, TypeFields)> = Vec::new();
        let mut data = Vec::new();
        for page in &slice {
            if !by_type.iter().any(|(k, _)| *k == page.page_type) {
                by_type.push((page.page_type.clone(), TypeFields::of(&self.site.registries, &page.page_type)));
            }
            let fields = &by_type.iter().find(|(k, _)| *k == page.page_type).expect("mapped above").1;
            data.push(self.present().page(page, &slugs, fields));
        }
        Ok(ApiAnswer::json(
            200,
            json!({
                "data": data,
                "meta": {
                    "current_page": page_number,
                    "last_page": ((total + per_page - 1) / per_page).max(1),
                    "per_page": per_page,
                    "total": total,
                },
            }),
        ))
    }

    /// Every page the token lists: the named ones, its parents and trees, and the parents'
    /// children of its types.
    async fn reachable(&self) -> Result<Vec<PageRow>, SiteError> {
        let scope = &self.token.scope;
        let mut ids: Vec<i64> = scope.page_ids.clone();
        ids.extend(&scope.parent_ids);
        ids.extend(scope.tree_members());
        let mut pages = self.site.store.pages(&ids).await?;
        for parent in &scope.parent_ids {
            pages.extend(self.site.store.children(*parent).await?);
        }
        pages.sort_by_key(|p| p.id);
        pages.dedup_by_key(|p| p.id);
        pages.retain(|p| scope.lists(p));
        Ok(pages)
    }

    /// The page `id` names, held to the token's scope: 404 when there is none, 403 out of reach.
    async fn find(&self, id: &str, is_write: bool) -> Result<Result<PageRow, ApiAnswer>, SiteError> {
        let page = match id.parse::<i64>() {
            Ok(id) => self.site.store.page(id).await?,
            Err(_) => None,
        };
        let Some(page) = page else { return Ok(Err(not_found())) };
        let scope = &self.token.scope;
        if !(if is_write { scope.writes(&page) } else { scope.reads(&page) }) {
            return Ok(Err(out_of_scope()));
        }
        Ok(Ok(page))
    }

    pub async fn show(&self, id: &str) -> Answer {
        match self.find(id, false).await? {
            Ok(page) => Ok(ApiAnswer::json(200, self.page_json(&page).await?)),
            Err(answer) => Ok(answer),
        }
    }

    /// `POST /pages`: a draft article under a category in reach. A parent that is missing or
    /// takes no article is a 422 on `parent_id`; a parent out of reach a 403.
    pub async fn create(&self, input: &Map<String, Value>) -> Answer {
        let type_fields = TypeFields::of(&self.site.registries, ARTICLE);
        if let Some(denied) = self.denied(input, &type_fields) {
            return Ok(denied);
        }
        let mut errors = Errors::default();
        let parent_id = match input.get("parent_id") {
            value if is_missing(value) => {
                errors.add("parent_id", required("parent_id"));
                None
            }
            Some(value) => as_integer(value).or_else(|| {
                errors.add("parent_id", not_integer("parent_id"));
                None
            }),
            None => None,
        };
        if let Some(parent_id) = parent_id {
            if !self.token.scope.reaches_parent(parent_id) {
                return Ok(out_of_scope());
            }
            match self.site.store.page(parent_id).await? {
                None => errors.add("parent_id", format!("Parent page [{parent_id}] is missing or trashed.")),
                Some(parent) if parent.page_type != CATEGORY => errors
                    .add("parent_id", format!("Page type [{}] cannot contain a [{ARTICLE}] child.", parent.page_type)),
                Some(_) => {}
            }
        }
        let rules = PageRules { locales: &self.locales, type_fields: &type_fields, is_create: true, is_system: false };
        rules.check(input, &mut errors);
        unknown_keys(input, &CREATE_KEYS, &mut errors);
        if !errors.is_empty() {
            return Ok(ApiAnswer::invalid(&errors));
        }
        let parent_id = parent_id.expect("validated");
        if !self.token.scope.allows_child(parent_id, ARTICLE) {
            return Ok(out_of_scope());
        }

        let mut page = PageRow {
            page_type: ARTICLE.into(),
            parent_id: Some(parent_id),
            status: "draft".into(),
            is_indexable: Some(true),
            // Blocks are not written through v1; the port has no starter blocks yet.
            content: Some(json!([])),
            ..PageRow::default()
        };
        let slugs = overlay(&mut page, input, &type_fields);
        page.id = self.site.store.insert_page(&page, self.now).await?;
        self.site.sync_slugs(&page, &slugs, &self.locales.active, &self.locales.default, self.now).await?;
        let stored = self.site.store.page(page.id).await?.unwrap_or(page);
        Ok(ApiAnswer::json(201, self.page_json(&stored).await?))
    }

    /// `PATCH /pages/{id}`: only the keys sent are checked, and only they are written.
    pub async fn update(&self, id: &str, input: &Map<String, Value>) -> Answer {
        let mut page = match self.find(id, true).await? {
            Ok(page) => page,
            Err(answer) => return Ok(answer),
        };
        let type_fields = TypeFields::of(&self.site.registries, &page.page_type);
        if let Some(denied) = self.denied(input, &type_fields) {
            return Ok(denied);
        }
        let mut errors = Errors::default();
        let rules = PageRules {
            locales: &self.locales,
            type_fields: &type_fields,
            is_create: false,
            is_system: page.is_system,
        };
        rules.check(input, &mut errors);
        unknown_keys(input, &UPDATE_KEYS, &mut errors);
        if !errors.is_empty() {
            return Ok(ApiAnswer::invalid(&errors));
        }
        let slugs = overlay(&mut page, input, &type_fields);
        self.site.store.update_page(&page, self.now).await?;
        self.site.sync_slugs(&page, &slugs, &self.locales.active, &self.locales.default, self.now).await?;
        let stored = self.site.store.page(page.id).await?.unwrap_or(page);
        Ok(ApiAnswer::json(200, self.page_json(&stored).await?))
    }

    /// `POST /pages/{id}/publish`: now, or at `published_at`. Refuses a page already
    /// published and one missing a name in a locale the site shows.
    pub async fn publish(&self, id: &str, input: &Map<String, Value>) -> Answer {
        let published_at = match input.get("published_at") {
            None | Some(Value::Null) => None,
            Some(Value::String(s)) if s.is_empty() => None,
            Some(value) => match value.as_str().and_then(parse_date) {
                Some(at) => Some(at),
                None => {
                    let mut errors = Errors::default();
                    errors.add("published_at", "The published at field must be a valid date.");
                    return Ok(ApiAnswer::invalid(&errors));
                }
            },
        };
        let mut page = match self.find(id, true).await? {
            Ok(page) => page,
            Err(answer) => return Ok(answer),
        };
        if page.status == "published" {
            return Ok(conflict("The page is already published."));
        }
        let mut errors = Errors::default();
        for locale in &self.locales.active {
            let name = page
                .translations(REQUIRED)
                .get(locale)
                .and_then(Value::as_str)
                .map(str::trim)
                .unwrap_or("")
                .to_string();
            if name.is_empty() {
                errors.add(
                    format!("translations.{locale}.{REQUIRED}"),
                    format!("The page has no name in \"{locale}\", which the site shows."),
                );
            }
        }
        // Without a date, a page keeps the stamp of an earlier publish; a first one is now.
        let published_at = published_at.or(page.published_at).unwrap_or(self.now);
        if page.unpublish_at.is_some_and(|at| at <= published_at) {
            errors.add("unpublish_at", "Unpublish date must be after the publish date.");
        }
        if !errors.is_empty() {
            return Ok(ApiAnswer::invalid(&errors));
        }
        page.status = "published".into();
        page.published_at = Some(published_at);
        self.site.store.update_page(&page, self.now).await?;
        let stored = self.site.store.page(page.id).await?.unwrap_or(page);
        Ok(ApiAnswer::json(200, self.page_json(&stored).await?))
    }

    /// `DELETE /pages/{id}`: drafts only; a published page is taken down in the admin.
    pub async fn delete(&self, id: &str) -> Answer {
        let page = match self.find(id, true).await? {
            Ok(page) => page,
            Err(answer) => return Ok(answer),
        };
        if page.status == "published" {
            return Ok(conflict("Only a draft can be deleted through the API. Unpublish the page in the admin first."));
        }
        if page.is_system {
            return Ok(conflict("System pages cannot be deleted."));
        }
        if !self.site.store.children(page.id).await?.is_empty() {
            return Ok(conflict("This page has child pages — move or delete them first."));
        }
        self.site.store.delete_page(page.id, self.now).await?;
        Ok(ApiAnswer::no_content())
    }

    /// A body key outside the token's field groups is a 403 listing the paths, before
    /// anything is checked or written. A token with no group writes every field.
    fn denied(&self, input: &Map<String, Value>, type_fields: &TypeFields) -> Option<ApiAnswer> {
        let scope = &self.token.scope;
        if scope.field_groups.is_empty() {
            return None;
        }
        let mut denied = Vec::new();
        let mut deny = |path: String, group: FieldGroup| {
            if !scope.allows_group(group) {
                denied.push(path);
            }
        };
        let seo = seo_keys();
        for (locale, texts) in input.get("translations").and_then(Value::as_object).into_iter().flatten() {
            for (key, value) in texts.as_object().into_iter().flatten() {
                let path = format!("translations.{locale}.{key}");
                if key == "seo" {
                    for seo_key in value.as_object().into_iter().flatten().map(|(k, _)| k) {
                        if seo.contains(&seo_key.as_str()) {
                            deny(format!("{path}.{seo_key}"), FieldGroup::Seo);
                        }
                    }
                } else if let Some(group) = FieldGroup::of_text_key(key) {
                    deny(path, group);
                }
            }
        }
        if input.contains_key("og_image") {
            deny("og_image".into(), FieldGroup::Seo);
        }
        if input.contains_key("image") {
            deny("image".into(), FieldGroup::Media);
        }
        if let Some(fields) = input.get("fields") {
            match fields.as_object() {
                None => deny("fields".into(), FieldGroup::Type),
                Some(map) => {
                    for key in map.keys().filter(|k| type_fields.get(k).is_some()) {
                        deny(format!("fields.{key}"), FieldGroup::Type);
                    }
                }
            }
        }
        (!denied.is_empty()).then(|| {
            ApiAnswer::json(403, json!({ "message": "This token may not write these fields.", "fields": denied }))
        })
    }
}

/// Lays the sent keys over `page`; returns the slugs the author chose, by locale.
fn overlay(page: &mut PageRow, input: &Map<String, Value>, type_fields: &TypeFields) -> Vec<(String, String)> {
    let mut seo = page.seo.as_ref().and_then(Value::as_object).cloned().unwrap_or_default();
    let mut slugs = Vec::new();
    for (locale, texts) in input.get("translations").and_then(Value::as_object).into_iter().flatten() {
        for (key, value) in texts.as_object().into_iter().flatten() {
            match key.as_str() {
                // A null or blank slug keeps the stored one.
                "slug" => {
                    if let Some(slug) = value.as_str().filter(|s| !s.trim().is_empty()) {
                        slugs.push((locale.clone(), slug.to_string()));
                    }
                }
                "seo" => {
                    for (seo_key, text) in value.as_object().into_iter().flatten() {
                        let entry = seo.entry(seo_key.clone()).or_insert_with(|| json!({}));
                        if !entry.is_object() {
                            *entry = json!({});
                        }
                        entry[locale] = json!(text.as_str().unwrap_or(""));
                    }
                }
                "body" => {
                    let nodes = value.as_str().filter(|t| !t.trim().is_empty()).map(richtext::from_html);
                    set_translation(page, "body", locale, nodes);
                }
                column => {
                    let text = value.as_str().filter(|t| !t.is_empty()).map(|t| json!(t));
                    set_translation(page, column, locale, text);
                }
            }
        }
    }
    if let Some(image) = input.get("image") {
        page.image = (!image.is_null()).then(|| image.as_str().map_or_else(|| image.to_string(), str::to_string));
    }
    if let Some(image) = input.get("og_image") {
        let id = if image.is_null() {
            String::new()
        } else {
            image.as_str().map_or_else(|| image.to_string(), str::to_string)
        };
        seo.insert("og_image".into(), json!(id));
    }
    if let Some(fields) = input.get("fields").and_then(Value::as_object) {
        let stored = page.fields.as_ref().and_then(Value::as_object).cloned().unwrap_or_default();
        page.fields = Some(Value::Object(type_fields.overlay(stored, fields)));
    }
    if Some(&seo) != page.seo.as_ref().and_then(Value::as_object) && !(seo.is_empty() && page.seo.is_none()) {
        page.seo = Some(Value::Object(seo));
    }
    slugs
}

/// Sets one locale of a translatable column; `None` (or a blank text) removes the locale,
/// as spatie/laravel-translatable does.
fn set_translation(page: &mut PageRow, column: &str, locale: &str, value: Option<Value>) {
    let slot = match column {
        "name" => &mut page.name,
        "title" => &mut page.title,
        "heading" => &mut page.heading,
        "summary" => &mut page.summary,
        "body" => &mut page.body,
        _ => return,
    };
    let mut map = slot.as_ref().and_then(Value::as_object).cloned().unwrap_or_default();
    match value {
        Some(value) => {
            map.insert(locale.into(), value);
        }
        None => {
            map.remove(locale);
        }
    }
    *slot = (!map.is_empty()).then_some(Value::Object(map));
}

/// An ISO 8601 date-time, `Y-m-d H:i:s` (UTC) or `Y-m-d` (midnight UTC), as Unix seconds.
fn parse_date(text: &str) -> Option<i64> {
    let text = text.trim();
    if let Ok(at) = chrono::DateTime::parse_from_rfc3339(text) {
        return Some(at.timestamp());
    }
    for format in ["%Y-%m-%d %H:%M:%S", "%Y-%m-%dT%H:%M:%S", "%Y-%m-%d %H:%M"] {
        if let Ok(at) = chrono::NaiveDateTime::parse_from_str(text, format) {
            return Some(at.and_utc().timestamp());
        }
    }
    chrono::NaiveDate::parse_from_str(text, "%Y-%m-%d")
        .ok()
        .and_then(|d| d.and_hms_opt(0, 0, 0))
        .map(|t| t.and_utc().timestamp())
}
