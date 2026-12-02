use tbtop_admin::dsl::{FieldBuilder, S};
use tbtop_admin::fields;

use crate::layout::Layout;

/// Header and footer links and a copyright line, filled once.
#[crate::layout(shell)]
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
