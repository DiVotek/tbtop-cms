//! What the cms ships: the `page` type, the Hero block and the default Shell.

mod hero;
mod shell;

pub use hero::{HeroBlock, safe_href};
pub use shell::DefaultShell;

use crate::page_type::PageType;

/// The plain `page` type.
#[crate::page_type(key = "page")]
#[derive(Default)]
pub struct BasicPage;

impl PageType for BasicPage {}
