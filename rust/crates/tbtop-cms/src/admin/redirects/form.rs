//! The redirect form: fields, loading a row into it and saving it. A port of PHP
//! `RedirectForm` and `RedirectFormOptions`.

use crate::admin::{tr, ui_locale};
use serde_json::{Map, Value, json};
use tbtop_admin::prelude::*;

use super::REDIRECTS_SOURCE;
use crate::redirects::{RedirectError, RedirectInput};
use crate::site::Site;

/// The select value for "every locale": the client's select forbids an empty value.
pub(in crate::admin) const ALL_LOCALES: &str = "all";

pub(in crate::admin) fn fields(s: &S, locales: &[FieldOption]) -> Node {
    let ui = ui_locale(s);
    s.stack((
        s.text("from_path")
            .label(tr(ui, "redirects.fields.from_path"))
            .required()
            .helper_text(tr(ui, "redirects.helpers.from_path")),
        s.text("to_path")
            .label(tr(ui, "redirects.fields.to_path"))
            .required()
            .helper_text(tr(ui, "redirects.helpers.to_path")),
        s.select("locale")
            .label(tr(ui, "redirects.columns.locale"))
            .options(locales.to_vec())
            .default_value(ALL_LOCALES),
        s.select("status_code")
            .label(tr(ui, "redirects.columns.status"))
            .required()
            .options(statuses(ui))
            .default_value("301"),
    ))
}

pub(in crate::admin) fn statuses(ui: &str) -> [FieldOption; 2] {
    [301, 302].map(|code| FieldOption::new(code.to_string(), status_label(ui, code)))
}

/// "301 Permanent", "302 Temporary" in the panel's locale (PHP's `redirects.statuses.*`).
pub(in crate::admin) fn status_label(ui: &str, code: i64) -> String {
    tr(ui, &format!("redirects.statuses.{code}"))
}

/// "All locales", then each frontend language.
pub(in crate::admin) async fn locale_options(s: &S, site: &Site) -> Result<Vec<FieldOption>, AdminError> {
    let ui = ui_locale(s);
    let languages = site.store.languages().await.map_err(AdminError::internal)?;
    let mut options = vec![FieldOption::new(ALL_LOCALES, tr(ui, "redirects.locale_all"))];
    options.extend(languages.into_iter().filter(|l| l.is_frontend_active).map(|l| FieldOption::new(l.locale, l.name)));
    Ok(options)
}

pub(super) async fn load(site: &Site, id: Option<i64>, ui: &str) -> Result<Value, AdminError> {
    let row = match id {
        Some(id) => site.store.redirect_by_id(id).await.map_err(AdminError::internal)?,
        None => None,
    };
    let row = row.ok_or_else(|| AdminError::not_found(tr(ui, "redirects.rust.no_redirect")))?;
    Ok(json!({
        "from_path": row.from_path,
        "to_path": row.to_path,
        "locale": row.locale.unwrap_or_else(|| ALL_LOCALES.into()),
        "status_code": row.status_code.to_string(),
    }))
}

/// Saves the form; a rejected value keeps the modal open with the reason.
pub(super) async fn save(
    site: &Site,
    form: &Map<String, Value>,
    id: Option<i64>,
    done: &str,
) -> Result<Effects, AdminError> {
    let now = laravel::now().timestamp().as_second();
    match site.save_redirect(&input(form), id, now).await {
        Ok(_) => Ok(Effects::new().notify(done).close_modal().refresh_table(REDIRECTS_SOURCE)),
        Err(RedirectError::Invalid { message, .. }) => Ok(Effects::new().halt_modal(message)),
        Err(RedirectError::Store(e)) => Err(AdminError::internal(e)),
    }
}

pub(in crate::admin) fn input(form: &Map<String, Value>) -> RedirectInput {
    let text = |key: &str| form.get(key).and_then(Value::as_str).unwrap_or_default().trim().to_string();
    let locale = text("locale");
    RedirectInput {
        locale: (!locale.is_empty() && locale != ALL_LOCALES).then_some(locale),
        from: text("from_path"),
        to: text("to_path"),
        status: text("status_code").parse().unwrap_or(301),
    }
}
