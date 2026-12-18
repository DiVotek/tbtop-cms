use tbtop_cms::prelude::*;

/// What clients say. The `pages` field ties a review to the services it is about, for a
/// block's "related to the page" mode.
#[collection]
#[derive(Default)]
pub struct Reviews;

impl Collection for Reviews {
    fn label(&self) -> &str {
        "Reviews"
    }

    fn singular_label(&self) -> &str {
        "Review"
    }

    fn fields(&self, s: &S) -> Vec<FieldBuilder> {
        fields![
            s.text("author").label("Author").required(),
            s.textarea("quote").label("Quote").translatable(),
            pages("services").label("About"),
        ]
    }
}
