//! The built-in collections: the site's phones, emails and social links.

use tbtop_admin::dsl::{FieldBuilder, S};
use tbtop_admin::prelude::Rule;

use super::Collection;
use tbtop_admin::fields;

/// The site's phone numbers, in the editor's order.
#[derive(Default)]
pub struct Phones;

impl Phones {
    pub const KEY: &'static str = "phones";
}

impl Collection for Phones {
    fn label(&self) -> &str {
        "Phones"
    }

    fn singular_label(&self) -> &str {
        "phone"
    }

    fn fields(&self, s: &S) -> Vec<FieldBuilder> {
        fields![s.text("number").label("Number").placeholder("+380 44 000 00 00").required().rule(Rule::max(40))]
    }
}

/// The site's email addresses.
#[derive(Default)]
pub struct Emails;

impl Emails {
    pub const KEY: &'static str = "emails";
}

impl Collection for Emails {
    fn label(&self) -> &str {
        "Emails"
    }

    fn singular_label(&self) -> &str {
        "email"
    }

    fn fields(&self, s: &S) -> Vec<FieldBuilder> {
        fields![
            s.text("address").label("Address").placeholder("hello@example.com").email().required().rule(Rule::max(190))
        ]
    }
}

/// The site's social links (`TG` → a Telegram channel).
#[derive(Default)]
pub struct Socials;

impl Socials {
    pub const KEY: &'static str = "socials";
}

impl Collection for Socials {
    fn label(&self) -> &str {
        "Social links"
    }

    fn singular_label(&self) -> &str {
        "social link"
    }

    fn title_field(&self) -> Option<String> {
        Some("name".into())
    }

    fn fields(&self, s: &S) -> Vec<FieldBuilder> {
        fields![
            s.text("name").label("Name").placeholder("Telegram").rule(Rule::max(40)),
            s.text("label").label("Short label").placeholder("TG").required().rule(Rule::max(8)),
            s.text("href").label("Link").url().required().rule(Rule::max(255)),
        ]
    }
}
