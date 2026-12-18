use tbtop_cms::prelude::*;

use crate::cms::collections::Reviews;

/// A heading over reviews. The `collection` field resolves to `[{id, author, quote, services}]`:
/// all of them, the latest few, those about the page, or picked by hand.
#[block(kind = "reviews")]
#[derive(Default)]
pub struct ReviewsBlock;

impl Block for ReviewsBlock {
    fn label(&self) -> Option<&str> {
        Some("Reviews")
    }

    fn form(&self, s: &S) -> Vec<FieldBuilder> {
        fields![
            s.text("heading").label("Heading").translatable(),
            collection("items", Reviews::KEY).label("Reviews").max(6),
        ]
    }
}
