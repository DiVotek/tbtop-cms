//! `/admin/cms/seo-settings`: what the site reads for search engines and AI agents, one
//! tab per topic. A port of PHP `SeoSettingsPage` without the tabs for features the spike
//! has not ported (identity, integrations, 404 log, IndexNow, the default OG image).

use crate::admin::{tr, ui_locale};
use serde_json::{Map, Value, json};
use tbtop_admin::prelude::*;

use super::NAV_GROUP;
use super::form::{SettingsForm, keyed};
use crate::site::Site;

pub struct SeoSettingsPage {
    pub(in crate::admin) site: Site,
}

/// Field → store key of every field that is not per page type.
const MAP: [(&str, &str); 20] = [
    ("seo_indexing_enabled", "seo.indexing_enabled"),
    ("seo_sitemap_per_chunk", "seo.sitemap_per_chunk"),
    ("seo_robots_extra", "seo.robots_extra"),
    ("seo_title_template", "seo.title_template"),
    ("seo_description_template", "seo.description_template"),
    ("seo_title_separator", "seo.title_separator"),
    ("seo_default_description", "seo.default_description"),
    ("seo_twitter_card", "seo.twitter_card"),
    ("seo_default_og_image", "seo.default_og_image"),
    ("seo_llms_txt_enabled", "seo.llms_txt.enabled"),
    ("seo_llms_txt_summary", "seo.llms_txt.summary"),
    ("seo_llms_txt_types", "seo.llms_txt.types"),
    ("seo_llms_txt_per_type", "seo.llms_txt.per_type"),
    ("seo_markdown_enabled", "seo.markdown.enabled"),
    ("seo_llms_txt_intro", "seo.llms_txt.intro"),
    ("seo_content_signals_enabled", "seo.content_signals.enabled"),
    ("seo_content_signals_search", "seo.content_signals.search"),
    ("seo_content_signals_ai_input", "seo.content_signals.ai_input"),
    ("seo_not_found_enabled", "seo.not_found.enabled"),
    ("seo_not_found_retention_days", "seo.not_found.retention_days"),
];

#[async_trait]
impl Page for SeoSettingsPage {
    fn path(&self) -> &str {
        "cms/seo-settings"
    }

    fn title(&self) -> &str {
        "SEO"
    }

    fn nav_group(&self) -> Option<&str> {
        Some(NAV_GROUP)
    }

    fn icon(&self) -> Option<&str> {
        Some("search")
    }

    fn nav_sort(&self) -> i32 {
        30
    }

    async fn structure(&self, s: &S) -> Result<Node, AdminError> {
        let ui = ui_locale(s);
        let types = self.page_types();
        let mut map = keyed(&MAP);
        map.push(("seo_content_signals_ai_train".into(), "seo.content_signals.ai_train".into()));
        for (key, _) in &types {
            for slot in ["title", "description"] {
                map.push((type_field(key, slot), format!("seo.type_templates.{key}.{slot}")));
            }
        }
        let form = SettingsForm { site: self.site.clone(), map, defaults: defaults(), secrets: Vec::new() };
        let tabs = s.tabs().tabs([
            s.tab("indexing", tr(ui, "settings.seo.tabs.indexing")).schema(indexing(s)),
            s.tab("titles", tr(ui, "settings.rust.titles")).schema(titles(s)),
            s.tab("types", tr(ui, "settings.rust.page_types")).schema(type_templates(s, &types)),
            s.tab("social", tr(ui, "settings.rust.social")).schema(social(s)),
            s.tab("ai", tr(ui, "settings.rust.ai")).schema(ai(s, &types)),
            s.tab("not_found", "404 log").schema(not_found(s)),
        ]);
        form.page(s, "seoSettings", tabs.into_node()).await
    }
}

impl SeoSettingsPage {
    /// `(key, label)` of every registered page type.
    fn page_types(&self) -> Vec<(String, String)> {
        let types = &self.site.registries.page_types;
        types
            .keys()
            .into_iter()
            .map(|key| {
                let label = types.get(&key).and_then(|t| t.page_type.label().map(str::to_string));
                let label = label.unwrap_or_else(|| key.clone());
                (key, label)
            })
            .collect()
    }
}

/// The fallbacks the site applies, so a fresh install's selects are not blank.
fn defaults() -> Map<String, Value> {
    let mut defaults = Map::new();
    defaults.insert("seo_indexing_enabled".into(), json!(true));
    defaults.insert("seo_twitter_card".into(), json!("auto"));
    defaults.insert("seo_content_signals_search".into(), json!(true));
    defaults.insert("seo_content_signals_ai_input".into(), json!(true));
    defaults.insert("seo_content_signals_ai_train".into(), json!(false));
    defaults
}

fn type_field(key: &str, slot: &str) -> String {
    format!("seo_type_{key}_{slot}")
}

fn indexing(s: &S) -> Node {
    let ui = ui_locale(s);
    s.stack((
        s.boolean("seo_indexing_enabled")
            .label(tr(ui, "settings.seo.fields.indexing_enabled"))
            .helper_text(tr(ui, "settings.seo.helpers.indexing_enabled")),
        s.number("seo_sitemap_per_chunk")
            .label(tr(ui, "settings.rust.sitemap_entries_per_file"))
            .placeholder("1000")
            .rules([Rule::Integer, Rule::min(1), Rule::max(50000)]),
        s.textarea("seo_robots_extra")
            .label(tr(ui, "settings.seo.fields.robots_extra"))
            .placeholder("Crawl-delay: 10")
            .helper_text(tr(ui, "settings.rust.appended_to_robots_txt_below"))
            .rule(Rule::max(4000)),
    ))
}

fn titles(s: &S) -> Node {
    let ui = ui_locale(s);
    s.stack((
        s.text("seo_title_template")
            .label(tr(ui, "settings.seo.fields.title_template"))
            .translatable()
            .placeholder("{title} {sep} {site_name}")
            .helper_text(tr(ui, "settings.rust.title_placeholders"))
            .rule(Rule::max(255)),
        s.text("seo_description_template")
            .label(tr(ui, "settings.seo.fields.description_template"))
            .translatable()
            .placeholder("{description} {sep} {site_name}")
            .helper_text(tr(ui, "settings.rust.description_placeholders"))
            .rule(Rule::max(500)),
        s.text("seo_title_separator")
            .label(tr(ui, "settings.seo.fields.title_separator"))
            .placeholder("—")
            .rule(Rule::max(10)),
        s.textarea("seo_default_description")
            .label(tr(ui, "settings.seo.fields.default_description"))
            .translatable()
            .helper_text(tr(ui, "settings.rust.shown_on_pages_with_no"))
            .rule(Rule::max(500)),
    ))
}

/// A title and a description template per page type; blank falls back to the site-wide ones.
fn type_templates(s: &S, types: &[(String, String)]) -> Node {
    let ui = ui_locale(s);
    let mut nodes =
        vec![s.display_text(tr(ui, "settings.rust.left_empty_a_page_type")).variant(TextVariant::Muted).into_node()];
    for (key, label) in types {
        let title = s
            .text(type_field(key, "title"))
            .label(format!("{}: {label}", tr(ui, "settings.seo.fields.title_template")))
            .translatable();
        let description = s
            .text(type_field(key, "description"))
            .label(format!("{}: {label}", tr(ui, "settings.seo.fields.description_template")))
            .translatable();
        nodes.push(title.rule(Rule::max(255)).into_node());
        nodes.push(description.rule(Rule::max(500)).into_node());
    }
    s.stack(nodes)
}

fn social(s: &S) -> Node {
    let ui = ui_locale(s);
    s.stack((
        s.media("seo_default_og_image")
            .label(tr(ui, "settings.rust.default_social_image"))
            .accept(["image/*"])
            .helper_text(tr(ui, "settings.rust.shared_links_show_it_when")),
        s.select("seo_twitter_card")
            .label(tr(ui, "settings.seo.fields.twitter_card"))
            .options([
                FieldOption::new("auto", tr(ui, "settings.rust.automatic")),
                FieldOption::new("summary", tr(ui, "settings.seo.twitter_card.summary")),
                FieldOption::new("summary_large_image", tr(ui, "settings.seo.twitter_card.summary_large_image")),
            ])
            .helper_text(tr(ui, "settings.seo.helpers.twitter_card")),
    ))
}

fn not_found(s: &S) -> Node {
    let ui = ui_locale(s);
    s.stack((
        s.boolean("seo_not_found_enabled")
            .label(tr(ui, "settings.seo.fields.not_found_enabled"))
            .default_value(true)
            .helper_text(tr(ui, "settings.seo.helpers.not_found_enabled")),
        s.number("seo_not_found_retention_days")
            .label(tr(ui, "settings.seo.fields.not_found_retention_days"))
            .min(1)
            .default_value(90)
            .helper_text(
                "Rows not seen within this many days are deleted by the cms:not-found:prune command. The host must \
             schedule it; it does not run on its own.",
            ),
    ))
}

fn ai(s: &S, types: &[(String, String)]) -> Node {
    let ui = ui_locale(s);
    let llms_off = Cond::negate(Cond::truthy("seo_llms_txt_enabled"));
    let signals_off = Cond::negate(Cond::truthy("seo_content_signals_enabled"));
    let type_options = types.iter().map(|(key, label)| FieldOption::new(key.clone(), label.clone()));
    s.stack((
        s.boolean("seo_llms_txt_enabled")
            .label(tr(ui, "settings.seo.fields.llms_txt_enabled"))
            .helper_text(tr(ui, "settings.rust.serves_llms_txt_a_markdown")),
        s.textarea("seo_llms_txt_summary")
            .label(tr(ui, "settings.seo.fields.llms_txt_summary"))
            .translatable()
            .rule(Rule::max(500))
            .hidden_if(llms_off.clone()),
        s.checkboxlist("seo_llms_txt_types")
            .label(tr(ui, "settings.seo.fields.llms_txt_types"))
            .options(type_options.collect::<Vec<_>>())
            .helper_text(tr(ui, "settings.rust.leave_all_unticked_to_list"))
            .hidden_if(llms_off.clone()),
        s.number("seo_llms_txt_per_type")
            .label(tr(ui, "settings.seo.fields.llms_txt_per_type"))
            .placeholder("50")
            .hidden_if(llms_off),
        s.boolean("seo_markdown_enabled")
            .label(tr(ui, "settings.seo.fields.markdown_enabled"))
            .helper_text(tr(ui, "settings.rust.serves_every_live_page_as")),
        s.textarea("seo_llms_txt_intro")
            .label(tr(ui, "settings.seo.fields.llms_txt_intro"))
            .translatable()
            .rule(Rule::max(5000))
            .hidden_if(Cond::negate(Cond::any([
                Cond::truthy("seo_llms_txt_enabled"),
                Cond::truthy("seo_markdown_enabled"),
            ]))),
        s.boolean("seo_content_signals_enabled").label(tr(ui, "settings.seo.fields.content_signals_enabled")),
        s.boolean("seo_content_signals_search")
            .label(tr(ui, "settings.seo.fields.content_signals_search"))
            .hidden_if(signals_off.clone()),
        s.boolean("seo_content_signals_ai_input")
            .label(tr(ui, "settings.seo.fields.content_signals_ai_input"))
            .hidden_if(signals_off.clone()),
        s.boolean("seo_content_signals_ai_train")
            .label(tr(ui, "settings.seo.fields.content_signals_ai_train"))
            .hidden_if(signals_off),
    ))
}
