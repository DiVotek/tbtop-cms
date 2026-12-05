//! Discovery fills the registries from attributes; anything else can add entries at runtime.

use std::sync::Arc;

use tbtop_cms::blocks::{HeroBlock, resolve_list};
use tbtop_cms::locale::Locales;
use tbtop_cms::prelude::*;
use tbtop_cms::registry::{Discover, Registries, RegistryError};
use tbtop_cms::store::MemoryStore;
use tbtop_cms::{Site, SiteConfig};

#[block]
#[derive(Default)]
pub struct NavLinksBlock;

impl Block for NavLinksBlock {
    fn form(&self, _s: &S) -> Vec<FieldBuilder> {
        Vec::new()
    }
}

/// A block that is not a struct with an attribute: what a block declared in JavaScript
/// and run in a sandbox would register as.
struct Scripted(Value);

impl Block for Scripted {
    fn form(&self, _s: &S) -> Vec<FieldBuilder> {
        Vec::new()
    }

    async fn resolve(&self, _input: Input, _ctx: &ResolveContext) -> Result<Value, ResolveError> {
        Ok(self.0.clone())
    }
}

fn discovered() -> Registries {
    let registries = Registries::default();
    registries.discover(&Discover::All).unwrap();
    registries
}

#[test]
fn kind_comes_from_the_struct_name_without_block() {
    assert_eq!(NavLinksBlock::KIND, "NavLinks");
    assert_eq!(HeroBlock::KIND, "Hero");
}

#[test]
fn discovery_collects_attributes_from_every_linked_crate() {
    let registries = discovered();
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
fn a_kind_is_taken_once() {
    let registries = discovered();
    assert_eq!(
        registries.blocks.register("Hero", Scripted(json!({}))),
        Err(RegistryError::Duplicate { what: "Block", key: "Hero".into() })
    );
}

#[tokio::test]
async fn a_block_registered_at_runtime_renders_like_a_declared_one() {
    let registries = Arc::new(discovered());
    registries.blocks.register("Pricing", Scripted(json!({ "plans": 3 }))).unwrap();
    let site = Site { registries, store: Arc::new(MemoryStore::default()), config: SiteConfig::default() };
    let locales = Locales { locale: "en".into(), fallback: "en".into(), all: vec!["en".into()] };
    let ctx = ResolveContext::new(&site, locales, None, 0);

    let content = [json!({ "id": "p1", "kind": "Pricing", "active": true, "data": {} })];
    let blocks = resolve_list(&content, &ctx).await;

    assert_eq!(blocks.len(), 1);
    assert_eq!(blocks[0].props, json!({ "plans": 3 }));
}
