//! The host of the golden `landing` scenario, as a Laravel for Rust app would write it:
//! the PHP `tests/Golden/Host` classes plus the workbench FAQ block.

use serde_json::{Map, Value, json};
use tbtop_admin::dsl::{FieldBuilder, S};
use tbtop_admin::fields;
use tbtop_cms::block::typed_input;
use tbtop_cms::fields::blocks;
use tbtop_cms::{Block, BlockError, Layout, PageType, ResolveContext, SchemaContext};

/// `landing` pages render in the `promo` layout.
#[tbtop_cms::page_type(layout = PromoLayout)]
#[derive(Default)]
pub struct LandingType;

impl PageType for LandingType {}

/// A tagline and a banner block list, filled once for every landing page.
#[tbtop_cms::layout]
#[derive(Default)]
pub struct PromoLayout;

impl Layout for PromoLayout {
    fn label(&self) -> &str {
        "Promo"
    }

    fn fields(&self, s: &S) -> Vec<FieldBuilder> {
        fields![s.text("tagline").translatable(), blocks("banner")]
    }
}

/// Questions and answers; publishes a FAQPage schema.org node.
#[tbtop_cms::block(kind = "faq")]
#[derive(Default)]
pub struct FaqBlock;

#[derive(serde::Deserialize)]
struct FaqInput {
    #[serde(default)]
    heading: Value,
    #[serde(default)]
    items: Vec<Value>,
}

fn text(v: &Value) -> String {
    tbtop_cms::form_resolver::php_string(v).unwrap_or_default()
}

impl Block for FaqBlock {
    fn label(&self) -> Option<&str> {
        Some("FAQ")
    }

    fn form(&self, s: &S) -> Vec<FieldBuilder> {
        fields![
            s.text("heading").label("Heading").translatable(),
            s.repeater("items").label("Questions").fields(fields![
                s.text("question").label("Question").translatable(),
                s.textarea("answer").label("Answer").translatable(),
            ]),
        ]
    }

    fn resolve(&self, input: &Map<String, Value>, _ctx: &ResolveContext) -> Result<Value, BlockError> {
        let input: FaqInput = typed_input(input)?;
        let items: Vec<Value> = input
            .items
            .iter()
            .filter(|i| i.is_object())
            .map(|i| json!({ "question": text(&i["question"]), "answer": text(&i["answer"]) }))
            .collect();
        Ok(json!({ "heading": text(&input.heading), "items": items }))
    }

    fn to_schema(&self, props: &Value, ctx: &SchemaContext) -> Option<Value> {
        let main: Vec<Value> = props["items"]
            .as_array()?
            .iter()
            .filter(|i| !text(&i["question"]).trim().is_empty())
            .map(|i| {
                json!({
                    "@type": "Question",
                    "name": text(&i["question"]).trim(),
                    "acceptedAnswer": { "@type": "Answer", "text": text(&i["answer"]) },
                })
            })
            .collect();
        (!main.is_empty()).then(|| {
            json!({
                "@context": "https://schema.org",
                "@type": "FAQPage",
                "mainEntityOfPage": ctx.url,
                "mainEntity": main,
            })
        })
    }
}
