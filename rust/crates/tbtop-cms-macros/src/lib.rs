//! Discovery attributes for `tbtop-cms`.
//!
//! Each attribute leaves the struct as written, adds a `KIND`/`KEY` constant and submits a
//! registration through `inventory`, the way Laravel for Rust's `#[singleton]` does. The cms
//! service provider collects them at boot into registries that also take entries at runtime.
//!
//! - `#[block]`: kind = struct name without a `Block` suffix (`NavLinksBlock` -> `NavLinks`),
//!   like PHP `Block::kind()`. Override with `#[block(kind = "faq")]`.
//! - `#[page_type]`: key = struct name without a `Type` suffix, snake_case
//!   (`ArticleType` -> `article`). Override with `key = ".."`; name a layout with
//!   `layout = LandingLayout`.
//! - `#[layout]`: key = struct name without a `Layout` suffix, snake_case. `#[layout(shell)]`
//!   marks the Shell (key `shell`).
//!
//! The struct must implement `Default` (the registry builds one instance) and the matching
//! trait (`Block`, `PageType`, `Layout`).

use proc_macro::TokenStream;
use quote::quote;
use syn::parse::Parser;
use syn::punctuated::Punctuated;
use syn::{Expr, ExprLit, ItemStruct, Lit, Meta, Path, Token, parse_macro_input};

#[derive(Default)]
struct Args {
    name: Option<String>,
    layout: Option<Path>,
    shell: bool,
}

fn parse_args(attr: TokenStream, name_key: &str) -> syn::Result<Args> {
    let metas = Punctuated::<Meta, Token![,]>::parse_terminated.parse(attr)?;
    let mut args = Args::default();
    for meta in metas {
        match &meta {
            Meta::Path(p) if p.is_ident("shell") => args.shell = true,
            Meta::NameValue(nv) if nv.path.is_ident(name_key) => {
                let Expr::Lit(ExprLit { lit: Lit::Str(s), .. }) = &nv.value else {
                    return Err(syn::Error::new_spanned(&nv.value, "expected a string literal"));
                };
                args.name = Some(s.value());
            }
            Meta::NameValue(nv) if nv.path.is_ident("layout") => {
                let Expr::Path(p) = &nv.value else {
                    return Err(syn::Error::new_spanned(&nv.value, "expected a layout type"));
                };
                args.layout = Some(p.path.clone());
            }
            other => return Err(syn::Error::new_spanned(other, "unknown argument")),
        }
    }
    Ok(args)
}

fn strip_suffix(name: &str, suffix: &str) -> String {
    match name.strip_suffix(suffix) {
        Some(rest) if !rest.is_empty() => rest.to_string(),
        _ => name.to_string(),
    }
}

fn snake(name: &str) -> String {
    let mut out = String::new();
    for (i, c) in name.chars().enumerate() {
        if c.is_uppercase() {
            if i > 0 {
                out.push('_');
            }
            out.extend(c.to_lowercase());
        } else {
            out.push(c);
        }
    }
    out
}

/// Registers a block kind. See the crate docs.
#[proc_macro_attribute]
pub fn block(attr: TokenStream, item: TokenStream) -> TokenStream {
    let args = match parse_args(attr, "kind") {
        Ok(a) => a,
        Err(e) => return e.to_compile_error().into(),
    };
    let item = parse_macro_input!(item as ItemStruct);
    let ident = &item.ident;
    let kind = args.name.unwrap_or_else(|| strip_suffix(&ident.to_string(), "Block"));
    quote! {
        #item
        impl #ident {
            /// Stored on every content row; renaming it orphans them.
            pub const KIND: &'static str = #kind;
        }
        ::tbtop_cms::__private::inventory::submit! {
            ::tbtop_cms::__private::BlockEntry::new(#kind, ::core::env!("CARGO_CRATE_NAME"), || {
                ::std::sync::Arc::new(<#ident as ::core::default::Default>::default())
            })
        }
    }
    .into()
}

/// Registers a page type. See the crate docs.
#[proc_macro_attribute]
pub fn page_type(attr: TokenStream, item: TokenStream) -> TokenStream {
    let args = match parse_args(attr, "key") {
        Ok(a) => a,
        Err(e) => return e.to_compile_error().into(),
    };
    let item = parse_macro_input!(item as ItemStruct);
    let ident = &item.ident;
    let key = args.name.unwrap_or_else(|| snake(&strip_suffix(&ident.to_string(), "Type")));
    let layout = match args.layout {
        Some(path) => quote! { ::core::option::Option::Some(<#path>::KEY) },
        None => quote! { ::core::option::Option::None },
    };
    quote! {
        #item
        impl #ident {
            /// `pages.type`; renaming it orphans stored pages.
            pub const KEY: &'static str = #key;
        }
        ::tbtop_cms::__private::inventory::submit! {
            ::tbtop_cms::__private::PageTypeEntry::new(#key, #layout, ::core::env!("CARGO_CRATE_NAME"), || {
                ::std::sync::Arc::new(<#ident as ::core::default::Default>::default())
            })
        }
    }
    .into()
}

/// Registers a layout (or the Shell). See the crate docs.
#[proc_macro_attribute]
pub fn layout(attr: TokenStream, item: TokenStream) -> TokenStream {
    let args = match parse_args(attr, "key") {
        Ok(a) => a,
        Err(e) => return e.to_compile_error().into(),
    };
    let item = parse_macro_input!(item as ItemStruct);
    let ident = &item.ident;
    let key = if args.shell {
        "shell".to_string()
    } else {
        args.name.unwrap_or_else(|| snake(&strip_suffix(&ident.to_string(), "Layout")))
    };
    let shell = args.shell;
    quote! {
        #item
        impl #ident {
            /// Matches the React layout and addresses the stored values.
            pub const KEY: &'static str = #key;
        }
        ::tbtop_cms::__private::inventory::submit! {
            ::tbtop_cms::__private::LayoutEntry::new(#key, #shell, ::core::env!("CARGO_CRATE_NAME"), || {
                ::std::sync::Arc::new(<#ident as ::core::default::Default>::default())
            })
        }
    }
    .into()
}

/// Registers a settings group: `#[settings_group(key = "shop")]`, or the struct name in
/// snake case without a `Settings` suffix (`ShopSettings` → `shop`).
#[proc_macro_attribute]
pub fn settings_group(attr: TokenStream, item: TokenStream) -> TokenStream {
    let args = match parse_args(attr, "key") {
        Ok(a) => a,
        Err(e) => return e.to_compile_error().into(),
    };
    let item = parse_macro_input!(item as ItemStruct);
    let ident = &item.ident;
    let key = args.name.unwrap_or_else(|| snake(&strip_suffix(&ident.to_string(), "Settings")));
    quote! {
        #item
        impl #ident {
            /// The store prefix and admin URL segment; renaming it loses the saved values.
            pub const KEY: &'static str = #key;
        }
        ::tbtop_cms::__private::inventory::submit! {
            ::tbtop_cms::__private::SettingsGroupEntry::new(#key, ::core::env!("CARGO_CRATE_NAME"), || {
                ::std::sync::Arc::new(<#ident as ::core::default::Default>::default())
            })
        }
    }
    .into()
}
