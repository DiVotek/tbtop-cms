//! The pages field in the page editor: its select searches pages through the admin's own
//! `select-options/{field}` endpoint.

use tbtop_admin::dsl::FieldBuilder;

use crate::admin::EditorContext;
use crate::links::with_page_options;

/// `field` (a renamed pages field) wired to search pages.
pub(super) fn editor_field(field: FieldBuilder, ctx: &EditorContext) -> FieldBuilder {
    with_page_options(field, &ctx.site, &ctx.default_locale)
}
