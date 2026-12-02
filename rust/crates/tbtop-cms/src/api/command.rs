//! `cms:api-token`: issues a token limited to the given pages, actions and field groups. A
//! port of PHP `ApiTokenCommand` without the user argument (the port has no users yet).

use laravel::console::{Console, command};
use laravel::container::Inject;

use super::scope::{FieldGroup, SiteAbility, TokenAction, TokenScope};
use crate::site::Site;

fn list(value: Option<&str>) -> Vec<String> {
    value.unwrap_or("").split(',').map(str::trim).filter(|v| !v.is_empty()).map(str::to_string).collect()
}

fn ids(option: &str, value: Option<&str>) -> Result<Vec<i64>, String> {
    let values = list(value);
    let bad: Vec<&str> = values.iter().filter(|v| v.parse::<i64>().is_err()).map(String::as_str).collect();
    if !bad.is_empty() {
        return Err(format!("These ids in --{option} are not valid pages: {}.", bad.join(", ")));
    }
    Ok(values.iter().filter_map(|v| v.parse().ok()).collect())
}

fn cases<T: Copy>(option: &str, value: Option<&str>, all: &[T], name: fn(T) -> &'static str) -> Result<Vec<T>, String> {
    let mut out = Vec::new();
    let mut unknown = Vec::new();
    for item in list(value) {
        match all.iter().copied().find(|case| name(*case) == item) {
            Some(case) => out.push(case),
            None => unknown.push(item),
        }
    }
    if unknown.is_empty() {
        return Ok(out);
    }
    let allowed: Vec<&str> = all.iter().map(|c| name(*c)).collect();
    Err(format!("Unknown value in --{option}: {}. Allowed: {}.", unknown.join(", "), allowed.join(", ")))
}

/// Issue a pages-API token limited to the given pages, actions and field groups.
#[command("cms:api-token")]
#[allow(clippy::too_many_arguments)]
pub async fn api_token(
    /// Comma-separated ids of categories: read the category, read and write its direct children.
    #[arg(long)]
    parents: Option<String>,
    /// Comma-separated ids of pages the token reaches alone, a system page (home) included.
    #[arg(long)]
    pages: Option<String>,
    /// Comma-separated ids of pages the token reaches with every descendant, system pages excluded.
    #[arg(long)]
    trees: Option<String>,
    /// Comma-separated child types written under the parents and trees.
    #[arg(long, default_value = "article")]
    types: String,
    /// Comma-separated read, create, update, publish, delete, media (default: all).
    #[arg(long)]
    actions: Option<String>,
    /// Comma-separated field groups seo, heading, text, url, type, media (default: all).
    #[arg(long)]
    fields: Option<String>,
    /// Comma-separated notfound:read, notfound:write, redirects:read, redirects:write.
    #[arg(long)]
    site: Option<String>,
    /// The token's name.
    #[arg(long, default_value = "cms-api")]
    name: String,
    console: &mut Console,
    cms: Inject<Site>,
) -> laravel::Result<u8> {
    let scope = (|| -> Result<TokenScope, String> {
        let mut scope = TokenScope {
            parent_ids: ids("parents", parents.as_deref())?,
            page_ids: ids("pages", pages.as_deref())?,
            tree_ids: ids("trees", trees.as_deref())?,
            child_types: list(Some(&types)),
            actions: cases("actions", actions.as_deref(), TokenAction::ALL, TokenAction::as_str)?,
            field_groups: cases("fields", fields.as_deref(), FieldGroup::ALL, FieldGroup::as_str)?,
            site: cases("site", site.as_deref(), SiteAbility::ALL, SiteAbility::as_str)?,
            ..TokenScope::default()
        };
        if !scope.reaches_anything() && scope.site.is_empty() {
            return Err("Name the pages the token may reach with --pages, --trees or --parents.".into());
        }
        if scope.actions.is_empty() {
            scope.actions = TokenAction::ALL.to_vec();
        }
        Ok(scope)
    })();
    let scope = match scope {
        Ok(scope) => scope,
        Err(message) => {
            console.error(message);
            return Ok(1);
        }
    };
    let categories = cms.store.pages(&scope.parent_ids).await.map_err(|e| laravel::Error::msg(e.to_string()))?;
    let wrong: Vec<String> = scope
        .parent_ids
        .iter()
        .filter(|id| !categories.iter().any(|p| p.id == **id && p.page_type == "category"))
        .map(i64::to_string)
        .collect();
    if !wrong.is_empty() {
        console.error(format!("These ids are not categories: {}.", wrong.join(", ")));
        return Ok(1);
    }
    let now = laravel::now().timestamp().as_second();
    let bearer = cms.issue_api_token(&name, &scope, None, now).await.map_err(|e| laravel::Error::msg(e.to_string()))?;
    console.info(format!("Token {name}: {}", scope.abilities().join(" ")));
    console.line("It is shown only once:");
    console.line(bearer);
    Ok(0)
}
