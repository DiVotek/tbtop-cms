//! Discovery fills the registries from attributes; anything else can add entries at runtime.

use std::sync::Arc;

use serde_json::{Map, Value, json};
use tbtop_admin::dsl::{FieldBuilder, S};
use tbtop_cms::registry::{Discover, Registries, RegistryError};
use tbtop_cms::{Block, BlockError, ResolveContext};

#[tbtop_cms::block]
#[derive(Default)]
pub struct NavLinksBlock;

impl Block for NavLinksBlock {
    fn form(&self, _s: &S) -> Vec<FieldBuilder> {
        Vec::new()
    }
}

/// A block that is not a Rust struct with an attribute: what a JS-declared block loaded
/// into a sandbox would register as.
struct Scripted(Value);

impl Block for Scripted {
    fn form(&self, _s: &S) -> Vec<FieldBuilder> {
        Vec::new()
    }

    fn resolve(&self, _input: &Map<String, Value>, _ctx: &ResolveContext) -> Result<Value, BlockError> {
        Ok(self.0.clone())
    }
}

#[test]
fn kind_comes_from_the_struct_name_without_block() {
    assert_eq!(NavLinksBlock::KIND, "NavLinks");
    assert_eq!(tbtop_cms::builtin::HeroBlock::KIND, "Hero");
}

#[test]
fn discovery_collects_attributes_from_every_linked_crate() {
    let registries = Registries::default();
    registries.discover(&Discover::All).unwrap();
    assert!(registries.blocks.has("NavLinks"), "this test crate's block");
    assert!(registries.blocks.has("Hero"), "the cms crate's block");
    assert!(registries.page_types.has("page"));
    assert!(registries.layouts.has("shell"));
}

#[test]
fn discovery_can_be_limited_to_named_crates() {
    let registries = Registries::default();
    registries.discover(&Discover::Crates(vec!["tbtop_cms".into()])).unwrap();
    assert!(registries.blocks.has("Hero"));
    assert!(!registries.blocks.has("NavLinks"));
}

#[test]
fn blocks_register_at_runtime_and_a_kind_is_taken_once() {
    let registries = Registries::default();
    registries.discover(&Discover::All).unwrap();
    registries.blocks.register("Pricing", Arc::new(Scripted(json!({ "plans": 3 })))).unwrap();
    assert!(registries.blocks.has("Pricing"));
    assert_eq!(
        registries.blocks.register("Hero", Arc::new(Scripted(json!({})))),
        Err(RegistryError::Duplicate { what: "Block", key: "Hero".into() })
    );
}
