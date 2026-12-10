//! Discovery attributes for `tbtop-cms`.
//!
//! Each attribute leaves the struct as written, adds a `KIND`/`KEY` constant and submits a
//! registration through `inventory`, the way Laravel for Rust's `#[singleton]` does. The cms
//! service provider collects them at boot into registries that also take entries at runtime.
//!
//! - `#[block]`: kind = struct name without a `Block` suffix (`NavLinksBlock` -> `NavLinks`),
//!   like PHP `Block::kind()`. Override with `#[block(kind = "faq")]`. A block that also
//!   implements `FormBlock` registers as a form (no `as_form`); `request = StoreCallback`
//!   writes that impl with the Request alone.
//! - `#[page_type]`: key = struct name without a `Type` suffix, snake_case
//!   (`ArticleType` -> `article`). Override with `key = ".."`; name a layout with
//!   `layout = LandingLayout`.
//! - `#[layout]`: key = struct name without a `Layout` suffix, snake_case. `#[layout(shell)]`
//!   marks the Shell (key `shell`).
//! - `#[field_type]` goes on the `impl FieldType for ..` block and fills in `KIND`: the type
//!   name without a `Field` suffix, snake_case (`StarsField` -> `stars`). Override with
//!   `#[field_type(kind = "..")]`, or write `const KIND` in the impl yourself.
//!
//! The struct must implement `Default` (the registry builds one instance) and the matching
//! trait (`Block`, `FieldType`, `PageType`, `Layout`).

use proc_macro::TokenStream;
use quote::quote;
use syn::parse::Parser;
use syn::punctuated::Punctuated;
use syn::{
    Expr, ExprLit, ImplItem, ItemImpl, ItemStruct, Lit, Meta, Path, Token, Type, parse_macro_input, parse_quote,
};

#[derive(Default)]
struct Args {
    name: Option<String>,
    layout: Option<Path>,
    request: Option<Path>,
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
            Meta::NameValue(nv) if nv.path.is_ident("request") => {
                let Expr::Path(p) = &nv.value else {
                    return Err(syn::Error::new_spanned(&nv.value, "expected a request type"));
                };
                args.request = Some(p.path.clone());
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
    let form_block = args.request.as_ref().map(|request| {
        quote! {
            impl ::tbtop_cms::submissions::FormBlock for #ident {
                type Request = #request;
            }
        }
    });
    quote! {
        #item
        impl #ident {
            /// Stored on every content row; renaming it orphans them.
            pub const KIND: &'static str = #kind;
        }
        #form_block
        ::tbtop_cms::__private::inventory::submit! {
            ::tbtop_cms::__private::BlockEntry::new(#kind, ::core::env!("CARGO_CRATE_NAME"), || {
                // A `FormBlock` registers as a form wherever its impl is written.
                #[allow(unused_imports)]
                use ::tbtop_cms::__private::{MakeBlock as _, MakeForm as _};
                (&&::tbtop_cms::__private::Make::<#ident>::new()).make()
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

/// Registers a field type and fills in its `KIND`. See the crate docs.
#[proc_macro_attribute]
pub fn field_type(attr: TokenStream, item: TokenStream) -> TokenStream {
    let args = match parse_args(attr, "kind") {
        Ok(a) => a,
        Err(e) => return e.to_compile_error().into(),
    };
    let mut item = parse_macro_input!(item as ItemImpl);
    if let Err(e) = fill_kind(&mut item, args.name) {
        return e.to_compile_error().into();
    }
    let self_ty = &item.self_ty;
    quote! {
        #item
        ::tbtop_cms::__private::inventory::submit! {
            ::tbtop_cms::__private::FieldTypeEntry::new(
                <#self_ty as ::tbtop_cms::forms::FieldType>::KIND,
                ::core::env!("CARGO_CRATE_NAME"),
                || ::std::sync::Arc::new(<#self_ty as ::core::default::Default>::default()),
            )
        }
    }
    .into()
}

/// Adds `const KIND` to the impl unless it declares one; both at once is an error.
fn fill_kind(item: &mut ItemImpl, kind: Option<String>) -> syn::Result<()> {
    let declared = item.items.iter().any(|i| matches!(i, ImplItem::Const(c) if c.ident == "KIND"));
    if declared {
        return match kind {
            Some(_) => Err(syn::Error::new_spanned(&item.self_ty, "`kind = ..` and `const KIND` both given")),
            None => Ok(()),
        };
    }
    let kind = match kind {
        Some(kind) => kind,
        None => snake(&strip_suffix(&type_name(&item.self_ty)?, "Field")),
    };
    item.items.insert(0, parse_quote! { const KIND: &'static str = #kind; });
    Ok(())
}

fn type_name(ty: &Type) -> syn::Result<String> {
    match ty {
        Type::Path(p) => match p.path.segments.last() {
            Some(segment) => Ok(segment.ident.to_string()),
            None => Err(syn::Error::new_spanned(ty, "expected a type name")),
        },
        _ => Err(syn::Error::new_spanned(ty, "expected a type name; give `kind = \"..\"`")),
    }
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

/// Registers a collection: `#[collection(key = "reviews")]`, or the struct name in snake case
/// (`Reviews` → `reviews`). Adds `KEY`.
#[proc_macro_attribute]
pub fn collection(attr: TokenStream, item: TokenStream) -> TokenStream {
    let args = match parse_args(attr, "key") {
        Ok(a) => a,
        Err(e) => return e.to_compile_error().into(),
    };
    let item = parse_macro_input!(item as ItemStruct);
    let ident = &item.ident;
    let key = args.name.unwrap_or_else(|| snake(&ident.to_string()));
    quote! {
        #item
        impl #ident {
            /// Stored with each entry; renaming it orphans the saved entries.
            pub const KEY: &'static str = #key;
        }
        ::tbtop_cms::__private::inventory::submit! {
            ::tbtop_cms::__private::CollectionEntry::new(#key, ::core::env!("CARGO_CRATE_NAME"), || {
                ::std::sync::Arc::new(<#ident as ::core::default::Default>::default())
            })
        }
    }
    .into()
}
