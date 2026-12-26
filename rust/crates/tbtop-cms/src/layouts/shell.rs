use crate::prelude::*;

/// Header and footer links and a copyright line, filled once. A host `#[layout(shell)]`
/// replaces it.
#[layout(shell)]
#[derive(Default)]
pub struct DefaultShell;

impl Layout for DefaultShell {
    fn label(&self) -> &str {
        "Shell"
    }

    fn fields(&self, s: &S) -> Vec<FieldBuilder> {
        let links = |name: &str| s.repeater(name).fields([FieldBuilder::custom("link", "link").label("Link")]);
        fields![
            links("header_links").label("Header links"),
            links("footer_links").label("Footer links"),
            s.text("copyright").label("Copyright").translatable(),
        ]
    }
}
