use tbtop_cms::prelude::*;

/// A heading and one button. The `link` field resolves to `{href, type, label}` on its own.
#[block(kind = "callout")]
#[derive(Default)]
pub struct CalloutBlock;

impl Block for CalloutBlock {
    fn label(&self) -> Option<&str> {
        Some("Callout")
    }

    fn form(&self, s: &S) -> Vec<FieldBuilder> {
        fields![s.text("heading").label("Heading").translatable(), link("cta").label("Button")]
    }
}
