# tbtop-cms for Laravel for Rust (spike)

A go/no-go spike, not a release. PHP (`src/`) stays the source of truth; this workspace
replays its golden fixtures (`tests/Golden/fixtures`) to prove the Rust side answers the same.

| Crate | What |
|---|---|
| `crates/tbtop-cms` | Registries, block content resolver, form resolver, locale flattening, layouts + Shell, page props, SEO subset, `ContentStore` (SQL on `laravel::db` + in-memory), `CmsServiceProvider`, admin pages table |
| `crates/tbtop-cms-macros` | `#[block]`, `#[page_type]`, `#[layout]`: submit a registration through `inventory` |
| `apps/spike` | The golden `landing` host (`LandingType`, `PromoLayout`, `faq`) as a Laravel for Rust app |

```bash
cargo test --workspace                       # golden landing parity (en, uk) + registry tests
cargo test -p tbtop-cms-spike --test golden_blog_probe -- --ignored --nocapture   # gaps on `blog`

cd apps/spike
export DB_CONNECTION=sqlite DATABASE_URL="sqlite://$PWD/storage/spike.sqlite?mode=rwc" APP_URL=http://localhost
export APP_KEY="base64:$(head -c32 /dev/urandom | base64)"
mkdir -p storage
../../target/debug/tbtop-cms-spike migrate --force
../../target/debug/tbtop-cms-spike golden:seed landing
../../target/debug/tbtop-cms-spike serve --port 8091
curl -H 'X-Inertia: true' localhost:8091/uk/pro-nas
curl -H 'Accept: application/json' localhost:8091/admin/cms/pages/tables/cms_pages
```

## Host API

```rust
#[tbtop_cms::block(kind = "faq")]          // kind defaults to the struct name without `Block`
#[derive(Default)]
pub struct FaqBlock;

impl Block for FaqBlock {
    fn form(&self, s: &S) -> Vec<FieldBuilder> { fields![s.text("heading").translatable()] }
    // resolve(): optional, default = every field by its kind
}

#[tbtop_cms::page_type(layout = PromoLayout)]   // key "landing" from `LandingType`
#[derive(Default)]
pub struct LandingType;
impl PageType for LandingType {}
```

Registries are runtime-fillable: `registries.blocks.register("Pricing", Arc::new(block))`
takes any `Arc<dyn Block>`, so a block declared elsewhere (e.g. JS in a sandbox) plugs in
the same way as an attribute one.

## Not ported in the spike

Richtext → HTML, media URLs, link/pages fields, shared blocks, system pages, settings
groups, contacts collections, the layout cache, SEO beyond the default path (templates,
per-page overrides other than title/description, article/identity/breadcrumb nodes, OG
image), markdown/llms.txt/sitemap, forms, API, localization of UI strings.
