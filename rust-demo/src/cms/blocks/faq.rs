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
                        "acceptedAnswer": { "@type": "Answer", "text": item["answer"] },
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
}
