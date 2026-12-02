//! The pages field in the page editor: its select searches pages through the admin's own
//! `select-options/{field}` endpoint.

use tbtop_admin::dsl::FieldBuilder;

use crate::links::with_page_options;
use crate::site::Site;

/// `field` (a renamed pages field) wired to search pages.
pub(crate) fn editor_field(field: FieldBuilder, site: &Site, default: &str) -> FieldBuilder {
    with_page_options(field, site, default)
}
