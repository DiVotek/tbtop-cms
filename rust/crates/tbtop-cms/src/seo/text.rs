//! The rendered `<title>` and description: per-type templates or the site suffix.
//! A port of PHP `SeoTemplates` + `SeoTextRenderer`.

use serde_json::{Map, Value};

use super::own::localized;
use crate::store::PageRow;

pub(crate) struct Templates<'a> {
    pub settings: &'a Map<String, Value>,
    pub locale: &'a str,
}

impl Templates<'_> {
    pub fn title(&self, page: &PageRow, base: &str, parent: &str) -> String {
        let template = self.template(page, "title", "seo.title_template");
        if template.is_empty() {
            return self.with_suffix(base);
        }
        self.render(&template, "{title}", base, parent)
    }

    pub fn description(&self, page: &PageRow, base: &str, parent: &str) -> String {
        let template = self.template(page, "description", "seo.description_template");
        if template.is_empty() {
            return base.to_string();
        }
        self.render(&template, "{description}", base, parent)
    }

    fn get(&self, key: &str) -> String {
        localized(self.settings.get(key), self.locale)
    }

    /// The subtype's template, the type's, then the site's.
    fn template(&self, page: &PageRow, slot: &str, site_key: &str) -> String {
        [page.subtype.as_deref(), Some(page.page_type.as_str())]
            .into_iter()
            .flatten()
            .map(|t| self.get(&format!("seo.type_templates.{t}.{slot}")))
            .find(|s| !s.is_empty())
            .unwrap_or_else(|| self.get(site_key))
    }

    fn with_suffix(&self, base: &str) -> String {
        let suffix = self.settings.get("seo.title_suffix").and_then(Value::as_str).unwrap_or_default();
        match (base.is_empty(), suffix.is_empty()) {
            (_, true) => base.to_string(),
            (true, false) => suffix.to_string(),
            (false, false) => format!("{base} {suffix}"),
        }
    }

    /// `{title}`/`{description}`, `{site_name}`, `{sep}`, `{parent}`; `{date}` is not
    /// ported (renders empty). Then whitespace and dangling separators are cleaned up.
    fn render(&self, template: &str, var: &str, value: &str, parent: &str) -> String {
        let site_name = self.settings.get("site.name").and_then(Value::as_str).unwrap_or_default();
        let separator = Some(self.get("seo.title_separator")).filter(|s| !s.is_empty()).unwrap_or_else(|| "—".into());
        let rendered = template
            .replace(var, value)
            .replace("{site_name}", site_name)
            .replace("{sep}", &separator)
            .replace("{parent}", parent)
            .replace("{date}", "");
        cleanup(&rendered, &separator)
    }
}

fn cleanup(rendered: &str, separator: &str) -> String {
    let collapsed = rendered.split_whitespace().collect::<Vec<_>>().join(" ");
    let mut parts: Vec<&str> = collapsed.split(separator).map(str::trim).collect();
    parts.retain(|p| !p.is_empty());
    parts.join(&format!(" {separator} "))
}
