use serde::Serialize;

use crate::prelude::*;

/// Reference form block: an anonymous contact form. Its fields (name, email, message) are
/// built in; the editor writes only the copy. Telling the team about a submission is the
/// cms's job, so [`FormBlock::handle`] keeps its default (nothing). PHP `ContactForm`.
#[block]
#[derive(Default)]
pub struct ContactFormBlock;

/// The visitor-facing fields: `(name, type)`.
const FIELDS: [(&str, &str); 3] = [("name", "text"), ("email", "email"), ("message", "textarea")];

#[derive(Serialize)]
#[serde(rename_all = "camelCase")]
struct ContactFormProps {
    heading: String,
    submit_label: String,
    success_message: String,
    fields: Vec<Field>,
}

#[derive(Serialize)]
struct Field {
    name: &'static str,
    label: &'static str,
    #[serde(rename = "type")]
    kind: &'static str,
    required: bool,
}

impl Block for ContactFormBlock {
    fn label(&self) -> Option<&str> {
        Some("Contact form")
    }

    fn description(&self) -> Option<&str> {
        Some(
            "Anonymous contact form. You edit the copy; the name, email, and message fields are built in. \
             Submissions mail the global notification recipients.",
        )
    }

    fn category(&self) -> Option<&str> {
        Some("forms")
    }

    fn form(&self, s: &S) -> Vec<FieldBuilder> {
        fields![
            s.text("heading").label("Heading").translatable(),
            s.text("submitLabel").label("Submit button label").translatable(),
            s.textarea("successMessage").label("Success message").translatable(),
        ]
    }

    /// The editor's copy, or the stock copy in the page locale where it is blank.
    async fn resolve(&self, input: Input, ctx: &ResolveContext) -> Result<Value, ResolveError> {
        let locale = ctx.locale();
        let copy = |key: &str, stock: Text| {
            let text = input.text(key);
            if text.trim().is_empty() { strings(locale, stock).to_string() } else { text }
        };
        let props = ContactFormProps {
            heading: copy("heading", Text::Heading),
            submit_label: copy("submitLabel", Text::Submit),
            success_message: copy("successMessage", Text::Success),
            fields: FIELDS
                .iter()
                .map(|&(name, kind)| Field { name, label: strings(locale, Text::Field(name)), kind, required: true })
                .collect(),
        };
        Ok(serde_json::to_value(props)?)
    }

    /// The heading and one line saying there is a form: an agent cannot fill it in, but can
    /// tell a reader where to.
    fn to_markdown(&self, props: &Value, ctx: &MarkdownContext) -> Option<String> {
        let heading = ctx.heading(props["heading"].as_str().unwrap_or_default(), 2);
        let line = ctx.text(Some(if ctx.locale() == "uk" {
            "На цій сторінці є форма зворотного зв'язку."
        } else {
            "This page has a contact form."
        }));
        Some(format!("{heading}\n\n{line}").trim().to_string())
    }

    fn as_form(&self) -> Option<&dyn AnyFormBlock> {
        Some(self)
    }
}

impl FormBlock for ContactFormBlock {
    fn rules(&self, _data: &Input, _ctx: &SubmitContext) -> SubmitRules {
        SubmitRules::new()
            .field("name", [Rule::required(), Rule::string(), Rule::max_length(200)])
            .field("email", [Rule::required(), Rule::email(), Rule::max_length(200)])
            .field("message", [Rule::required(), Rule::string(), Rule::max_length(5000)])
    }

    /// The built-in labels; the editor cannot change them.
    fn field_labels(&self, _data: &Input, locale: &str) -> Vec<(String, String)> {
        FIELDS.iter().map(|&(name, _)| (name.to_string(), strings(locale, Text::Field(name)).to_string())).collect()
    }
}

#[derive(Clone, Copy)]
enum Text {
    Heading,
    Submit,
    Success,
    Field(&'static str),
}

/// `tbtop-cms::forms.contact.*`.
fn strings(locale: &str, key: Text) -> &'static str {
    let uk = locale == "uk";
    match key {
        Text::Heading if uk => "Зв’яжіться з нами",
        Text::Heading => "Contact us",
        Text::Submit if uk => "Надіслати",
        Text::Submit => "Send",
        Text::Success if uk => "Дякуємо, ми з вами зв’яжемося.",
        Text::Success => "Thanks, we will be in touch.",
        Text::Field("name") if uk => "Ім’я",
        Text::Field("email") if uk => "Електронна пошта",
        Text::Field("message") if uk => "Повідомлення",
        Text::Field("name") => "Name",
        Text::Field("email") => "Email",
        Text::Field("message") => "Message",
        Text::Field(_) => "",
    }
}
