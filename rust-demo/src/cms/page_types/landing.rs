use tbtop_cms::prelude::*;

use crate::cms::layouts::PromoLayout;

/// Campaign pages: rendered in the promo layout.
#[page_type(layout = PromoLayout)]
#[derive(Default)]
pub struct LandingType;

impl PageType for LandingType {
    fn label(&self) -> Option<&str> {
        Some("Landing")
    }
}
