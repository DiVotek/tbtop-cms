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
            (Some(label), Some(href)) if crate::richtext::is_safe_url(&href) => Some(Cta { label, href }),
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

    /// The title as H2, the subtitle, and the call to action as a link.
    fn to_markdown(&self, props: &Value, ctx: &MarkdownContext) -> Option<String> {
        let cta = &props["cta"];
        let cta = if cta.is_object() {
            ctx.link(cta["label"].as_str().unwrap_or_default(), cta["href"].as_str().unwrap_or_default())
        } else {
            String::new()
        };
        let parts =
            [ctx.heading(props["title"].as_str().unwrap_or_default(), 2), ctx.text(props["subtitle"].as_str()), cta];
        Some(parts.into_iter().filter(|p| !p.is_empty()).collect::<Vec<_>>().join("\n\n"))
    }
}
