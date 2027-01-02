use tbtop_cms::prelude::*;

/// A tagline and a banner of blocks, filled once for every landing page.
#[layout]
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
