//! `/admin/cms/seo-settings`: what the site reads for search engines and AI agents, one
//! tab per topic. A port of PHP `SeoSettingsPage` without the tabs for features the spike
//! has not ported (identity, integrations, 404 log, IndexNow, the default OG image).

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
            s.tab("indexing", "Indexing").schema(indexing(s)),
            s.tab("titles", "Titles").schema(titles(s)),
            s.tab("types", "Page types").schema(type_templates(s, &types)),
            s.tab("social", "Social").schema(social(s)),
            s.tab("ai", "AI").schema(ai(s, &types)),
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
    s.stack((
        s.boolean("seo_indexing_enabled").label("Allow search engines to index this site").helper_text(
            "When off, robots.txt disallows crawling, the sitemap is disabled, and every page gets a noindex meta tag.",
        ),
        s.number("seo_sitemap_per_chunk").label("Sitemap entries per file").placeholder("1000").rules([
            Rule::Integer,
            Rule::min(1),
            Rule::max(50000),
        ]),
        s.textarea("seo_robots_extra")
            .label("Extra robots.txt rules")
            .placeholder("Crawl-delay: 10")
            .helper_text("Appended to robots.txt below the rules this site writes itself.")
            .rule(Rule::max(4000)),
    ))
}

fn titles(s: &S) -> Node {
    s.stack((
        s.text("seo_title_template")
            .label("Title template")
            .translatable()
            .placeholder("{title} {sep} {site_name}")
            .helper_text("Placeholders: {title}, {site_name}, {sep}, {parent}, {date}.")
            .rule(Rule::max(255)),
        s.text("seo_description_template")
            .label("Description template")
            .translatable()
            .placeholder("{description} {sep} {site_name}")
            .helper_text("Placeholders: {description}, {site_name}, {sep}, {parent}, {date}.")
            .rule(Rule::max(500)),
        s.text("seo_title_separator").label("Title separator").placeholder("—").rule(Rule::max(10)),
        s.textarea("seo_default_description")
            .label("Fallback description")
            .translatable()
            .helper_text("Shown on pages with no description of their own.")
            .rule(Rule::max(500)),
    ))
}

/// A title and a description template per page type; blank falls back to the site-wide ones.
fn type_templates(s: &S, types: &[(String, String)]) -> Node {
    let mut nodes = vec![
        s.display_text("Left empty, a page type uses the site-wide templates from the Titles tab.")
            .variant(TextVariant::Muted)
            .into_node(),
    ];
    for (key, label) in types {
        let title = s.text(type_field(key, "title")).label(format!("Title: {label}")).translatable();
        let description = s.text(type_field(key, "description")).label(format!("Description: {label}")).translatable();
        nodes.push(title.rule(Rule::max(255)).into_node());
        nodes.push(description.rule(Rule::max(500)).into_node());
    }
    s.stack(nodes)
}

fn social(s: &S) -> Node {
    s.stack((
        s.media("seo_default_og_image")
            .label("Default social image")
            .accept("image/*")
            .helper_text("Shared links show it when a page has no image of its own."),
        s.select("seo_twitter_card")
            .label("Twitter card type")
            .options([
                FieldOption::new("auto", "Automatic"),
                FieldOption::new("summary", "Summary"),
                FieldOption::new("summary_large_image", "Summary with large image"),
            ])
            .helper_text("How links to this site are presented when shared on X (Twitter)."),
    ))
}

fn not_found(s: &S) -> Node {
    s.stack((
        s.boolean("seo_not_found_enabled").label("Record missed paths").default_value(true).helper_text(
            "When off, requests that resolve to nothing are still 404s — they just stop being recorded in the 404 log.",
        ),
        s.number("seo_not_found_retention_days").label("Retention (days)").min(1).default_value(90).helper_text(
            "Rows not seen within this many days are deleted by the cms:not-found:prune command. The host must \
             schedule it; it does not run on its own.",
        ),
    ))
}

fn ai(s: &S, types: &[(String, String)]) -> Node {
    let llms_off = Cond::negate(Cond::truthy("seo_llms_txt_enabled"));
    let signals_off = Cond::negate(Cond::truthy("seo_content_signals_enabled"));
    let type_options = types.iter().map(|(key, label)| FieldOption::new(key.clone(), label.clone()));
    s.stack((
        s.boolean("seo_llms_txt_enabled").label("Publish llms.txt").helper_text(
            "Serves /llms.txt: a markdown map of the site for AI agents. Not served while indexing is off.",
        ),
        s.textarea("seo_llms_txt_summary")
            .label("Site summary for AI")
            .translatable()
            .rule(Rule::max(500))
            .hidden_if(llms_off.clone()),
        s.checkboxlist("seo_llms_txt_types")
            .label("Page types to list")
            .options(type_options.collect::<Vec<_>>())
            .helper_text("Leave all unticked to list every page type.")
            .hidden_if(llms_off.clone()),
        s.number("seo_llms_txt_per_type").label("Pages per type").placeholder("50").hidden_if(llms_off),
        s.boolean("seo_markdown_enabled")
            .label("Serve pages as markdown")
            .helper_text("Serves every live page as markdown at its URL plus .md. Not served while indexing is off."),
        s.textarea("seo_llms_txt_intro").label("Notes for AI").translatable().rule(Rule::max(5000)).hidden_if(
            Cond::negate(Cond::any([Cond::truthy("seo_llms_txt_enabled"), Cond::truthy("seo_markdown_enabled")])),
        ),
        s.boolean("seo_content_signals_enabled").label("Add Content-Signal to robots.txt"),
        s.boolean("seo_content_signals_search").label("Allow search indexing").hidden_if(signals_off.clone()),
        s.boolean("seo_content_signals_ai_input")
            .label("Allow use as AI input (answers, grounding)")
            .hidden_if(signals_off.clone()),
        s.boolean("seo_content_signals_ai_train").label("Allow AI training").hidden_if(signals_off),
    ))
}
