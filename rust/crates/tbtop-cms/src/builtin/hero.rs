use serde::{Deserialize, Serialize};
use serde_json::{Map, Value};
use tbtop_admin::dsl::{FieldBuilder, S};
use tbtop_admin::fields;

use crate::block::{Block, BlockError, ResolveContext, props, typed_input};

/// Full-width intro: headline, optional subtitle, image and a call-to-action button.
#[crate::block]
#[derive(Default)]
pub struct HeroBlock;

#[derive(Deserialize)]
struct Input {
    title: Option<Value>,
    subtitle: Option<Value>,
    image: Option<Value>,
    #[serde(rename = "ctaLabel")]
    cta_label: Option<Value>,
    #[serde(rename = "ctaHref")]
    cta_href: Option<Value>,
}

#[derive(Serialize)]
struct Props {
    title: String,
    subtitle: Option<String>,
    image: Option<String>,
    cta: Option<Cta>,
}

#[derive(Serialize)]
struct Cta {
    label: String,
    href: String,
}

impl Block for HeroBlock {
    fn label(&self) -> Option<&str> {
        Some("Hero")
    }

    fn description(&self) -> Option<&str> {
        Some("Full-width intro section: a headline, optional subtitle, image, and a call-to-action button.")
    }

    fn category(&self) -> Option<&str> {
        Some("content")
    }

    fn form(&self, s: &S) -> Vec<FieldBuilder> {
        fields![
            s.text("title").label("Title").translatable().required(),
            s.textarea("subtitle").label("Subtitle").translatable(),
            s.text("image").label("Image URL"),
            s.text("ctaLabel").label("CTA label").translatable(),
            s.text("ctaHref").label("CTA link"),
        ]
    }

    fn resolve(&self, input: &Map<String, Value>, _ctx: &ResolveContext) -> Result<Value, BlockError> {
        let input: Input = typed_input(input)?;
        let cta = match (clean(&input.cta_label), clean(&input.cta_href)) {
            (Some(label), Some(href)) if safe_href(&href) => Some(Cta { label, href }),
            _ => None,
        };
        props(Props {
            title: input.title.as_ref().and_then(crate::form_resolver::php_string).unwrap_or_default(),
            subtitle: clean(&input.subtitle),
            image: clean(&input.image),
            cta,
        })
    }
}

fn clean(v: &Option<Value>) -> Option<String> {
    let s = v.as_ref()?.as_str()?.trim();
    (!s.is_empty()).then(|| s.to_string())
}

/// An href a browser will not run as script: no scheme, or http(s)/mailto/tel.
pub fn safe_href(href: &str) -> bool {
    let parsed: String =
        href.trim_start_matches(|c: char| c <= ' ').chars().filter(|c| !matches!(c, '\t' | '\n' | '\r')).collect();
    let Some((scheme, _)) = parsed.split_once(':') else { return true };
    let mut chars = scheme.chars();
    let is_scheme = chars.next().is_some_and(|c| c.is_ascii_alphabetic())
        && chars.all(|c| c.is_ascii_alphanumeric() || matches!(c, '+' | '.' | '-'));
    !is_scheme || matches!(scheme.to_ascii_lowercase().as_str(), "http" | "https" | "mailto" | "tel")
}
