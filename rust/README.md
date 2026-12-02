# tbtop-cms for Laravel for Rust (spike)

A go/no-go spike, not a release. PHP (`src/`) stays the source of truth; the PHP golden
fixtures (`tests/Golden/fixtures`) prove the Rust side answers the same. The app that uses
these crates, and where to look at the public API, is [`../rust-demo`](../rust-demo).

| Crate | What |
|---|---|
| `crates/tbtop-cms` | Blocks, page types, layouts, the site's page props, the content store, the admin pages |
| `crates/tbtop-cms-macros` | `#[block]`, `#[page_type]`, `#[layout]`: register a struct at link time |

`crates/tbtop-cms/src`, one module per feature:

| Module | What |
|---|---|
| `blocks/` | `Block`, its object-safe twin, `Input`, `ResolveContext`, the block list resolver, the built-in Hero |
| `page_types/` | `PageType` and the built-in `page` type |
| `layouts/` | `Layout`, the default Shell, `{key, data}` for the site |
| `forms/` | Props from a form, one rule per field kind (PHP `FormResolver`); `FieldResolver` for kinds with their own resolver (`registries.fields`) |
| `links/` | The `link` field: `link(name)`, `ctx.link(value)` → `{href, type, label}`, its page picker in the editor |
| `loader/` | Per-request batching: lookups made while a page's blocks resolve together are one store call per entity |
| `locale/` | Locale maps flattened to one locale, blank values |
| `registry/` | The registries (fillable at runtime) and link-time discovery |
| `site/` | `Site::page()`: the Inertia props of `Cms/Page`, its route handler, SEO, breadcrumbs |
| `store/` | `ContentStore` on `laravel::db` (`SqlStore`) or in memory, the golden fixture loader |
| `admin/` | The pages table and the page editor on tbtop-admin (`TabletopAdmin::cms(site)`) |

```bash
cargo test --workspace      # registries, runtime blocks
cd ../rust-demo && cargo test   # golden landing parity (en, uk)
```

## Not ported in the spike

Richtext → HTML, media URLs, pages/collection fields, link shape validation on save,
shared blocks, system pages,
settings groups, contacts collections, the layout cache, SEO beyond the default path,
markdown/llms.txt/sitemap, forms, the API, UI string localization; in the editor: slugs,
revisions, locking, subtypes, the layout editor.

Dropped on purpose (agreed): `cms.layout` (pre-layouts block lists) and the
`site.contacts.*` lists in `cms.settings`.
