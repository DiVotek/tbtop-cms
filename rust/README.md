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
| `blocks/` | `Block`, its object-safe twin, `Input`, `ResolveContext`, the block list resolver, the built-in Hero and ContactForm |
| `page_types/` | `PageType` and the built-in `page`, `category` and `article` types |
| `layouts/` | `Layout`, the default Shell, `{key, data}` for the site |
| `forms/` | Props from a form, one rule per field kind (PHP `FormResolver`); `FieldResolver` for kinds with their own resolver (`registries.fields`) |
| `links/` | The `link` field: `link(name)`, `ctx.link(value)` → `{href, type, label}`, its page picker in the editor |
| `page_refs/` | The `pages` field: `pages(name)` → `[{id, name, url}]`, a searchable multiple select in the editor |
| `richtext/` | Stored richtext (Lexical) → HTML for props, → markdown for twins |
| `markdown/` | Markdown twins: negotiation, `MarkdownContext` for `Block::to_markdown` / `PageType::to_markdown`, text helpers |
| `seo/` | The `seo` prop: templates, canonical and alternates, Open Graph, JSON-LD |
| `loader/` | Per-request batching: lookups made while a page's blocks resolve together are one store call per entity |
| `locale/` | Locale maps flattened to one locale, blank values |
| `registry/` | The registries (fillable at runtime) and link-time discovery |
| `site/` | `Site::answer()`: a page (Inertia `Cms/Page`), a 404 page, a redirect, a markdown twin, `robots.txt`, `sitemap.xml`, `llms.txt`; the route handler, breadcrumbs |
| `redirects/` | An editor's redirect saves: PHP's checks (local `from`, allow-listed hosts, 301/302, unique per locale, not a page's path, no loop), `Site::save_redirect` |
| `settings/` | Settings as decoded JSON, `SettingsGroup` + `#[settings_group]`: stored as `{key}.{field}`, a public one is `cms.settings.{key}` on the site |
| `submissions/` | Visitor forms: `FormBlock` (rules, labels, `handle`), the submit route (`POST /_cms/forms/{locale}/{page}/{block}`: honeypot, validation, stored row, the block's handler), `action` / `honeypotField` on a form block's props |
| `store/` | `ContentStore` on `laravel::db` (`SqlStore`) or in memory, the golden fixture loader |
| `admin/` | On tbtop-admin (`TabletopAdmin::cms(site)`): pages and the page editor, redirects, the form submissions inbox and a page per submission, Site and SEO settings, a page per settings group |

```bash
cargo test --workspace      # registries, fields, redirects, settings, golden blog (18 + 4 forms) and closed-site (6) parity
cd ../rust-demo && cargo test   # golden landing parity (en, uk)
```

The blog golden test (`crates/tbtop-cms/tests/golden_blog.rs`) replays every page, file and
redirect case of `tests/Golden/fixtures/blog`: status, `Link` / `X-Robots-Tag` /
`Location`, and the props or body. `golden_forms.rs` replays its form cases: a valid submit
(the stored row, after delivery) and an invalid one (the 422 errors).

## Not ported in the spike

Media (the library: `media` fields resolve empty, no image URLs), collections (`collection`
fields resolve empty), notifications (a stored submission is marked delivered), forms
addressed by name (`HasForm`), submission comments and retry, the API, shared blocks, host-declared
system pages, secret settings, contacts collections (and their llms.txt lines), the
layout cache, canonical overrides, `{date}` in title templates, page images in the
sitemap, the empty-archive filter, paged archives, previews, the `tbtop-cms.seo.*` config
keys (settings only), `robots.txt` config and extensions, UI string localization (en/uk
strings are inline); in the editor: slugs, revisions, locking, subtypes, the layout
editor, link shape validation on save; in settings: the SEO identity, integrations, 404 log and
IndexNow tabs, the site logo and favicon (media).

Dropped on purpose (agreed): `cms.layout` (pre-layouts block lists) and the
`site.contacts.*` lists in `cms.settings`.
