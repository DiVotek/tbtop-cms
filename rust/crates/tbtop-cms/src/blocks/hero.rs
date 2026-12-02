use serde::Serialize;

use crate::prelude::*;

/// Full-width intro: headline, optional subtitle, image and a call-to-action button.
#[block]
#[derive(Default)]
pub struct HeroBlock;

#[derive(Serialize)]
struct HeroProps {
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

    /// The default field resolve, then the button only when both halves are set and the
    /// href is safe.
    async fn resolve(&self, input: Input, ctx: &ResolveContext) -> Result<Value, ResolveError> {
        let fields = ctx.resolve_fields(&self.form(&S::new()), &input).await;
        let text = |key: &str| fields.get(key).and_then(Value::as_str).map(str::to_string);
        let cta = match (text("ctaLabel"), text("ctaHref")) {
            (Some(label), Some(href)) if safe_href(&href) => Some(Cta { label, href }),
            _ => None,
        };
        let props = HeroProps {
            title: text("title").unwrap_or_default(),
            subtitle: text("subtitle"),
            image: text("image"),
            cta,
        };
        Ok(serde_json::to_value(props)?)
    }
}

/// An href a browser will not run as script: no scheme, or http(s)/mailto/tel.
fn safe_href(href: &str) -> bool {
    let parsed: String =
        href.trim_start_matches(|c: char| c <= ' ').chars().filter(|c| !matches!(c, '\t' | '\n' | '\r')).collect();
    let Some((scheme, _)) = parsed.split_once(':') else { return true };
    let mut chars = scheme.chars();
    let is_scheme = chars.next().is_some_and(|c| c.is_ascii_alphabetic())
        && chars.all(|c| c.is_ascii_alphanumeric() || matches!(c, '+' | '.' | '-'));
    !is_scheme || matches!(scheme.to_ascii_lowercase().as_str(), "http" | "https" | "mailto" | "tel")
}
