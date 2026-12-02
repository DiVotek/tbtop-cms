use tbtop_cms::prelude::*;

/// Questions and answers; publishes a schema.org FAQPage.
#[block(kind = "faq")]
#[derive(Default)]
pub struct FaqBlock;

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

    fn schema(&self, props: &Value, page: &SchemaContext) -> Option<Value> {
        let questions: Vec<Value> = props["items"]
            .as_array()?
            .iter()
            .filter_map(|item| {
                let question = item["question"].as_str()?.trim();
                (!question.is_empty()).then(|| {
                    json!({
                        "@type": "Question",
                        "name": question,
                        "acceptedAnswer": { "@type": "Answer", "text": item["answer"].as_str().unwrap_or_default() },
                    })
                })
            })
            .collect();
        (!questions.is_empty()).then(|| {
            json!({
                "@context": "https://schema.org",
                "@type": "FAQPage",
                "mainEntityOfPage": page.url,
                "mainEntity": questions,
            })
        })
    }

    /// The heading as H2, each question as H3 with its answer below.
    fn to_markdown(&self, props: &Value, ctx: &MarkdownContext) -> Option<String> {
        let mut parts = vec![ctx.heading(props["heading"].as_str().unwrap_or_default(), 2)];
        for item in props["items"].as_array().into_iter().flatten() {
            let question = ctx.heading(item["question"].as_str().unwrap_or_default(), 3);
            if !question.is_empty() {
                parts.push(format!("{question}\n\n{}", ctx.text(item["answer"].as_str())));
            }
        }
        Some(parts.into_iter().filter(|p| !p.is_empty()).collect::<Vec<_>>().join("\n\n"))
    }
}
