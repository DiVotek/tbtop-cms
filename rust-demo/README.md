# tbtop-cms Rust demo

A Laravel for Rust application on [`tbtop-cms`](../rust): the site of the PHP golden
`landing` scenario at `/`, its admin at `/admin`. It is laid out like a new
`laravel new --rust` application, and it is where the cms public API is reviewed.

```bash
bun install && bun run build            # the site and admin assets
cp .env.example .env                    # then set APP_KEY:
sed -i "s|^APP_KEY=|APP_KEY=base64:$(head -c32 /dev/urandom | base64)|" .env
mkdir -p storage/app
cargo run -- migrate --force && cargo run -- db:seed --force
cargo run -- serve                      # http://localhost:8000/about-us, /uk/pro-nas, /admin (pages, redirects, form submissions, settings)
cargo test                              # golden landing parity (en, uk)
```

What the host writes, by file:

| File | What |
|---|---|
| `src/cms/blocks/faq.rs` | A block: `#[block]`, its form, `async fn resolve`, a schema.org node |
| `src/cms/collections/reviews.rs` | A collection: `#[collection]`, its fields with a `pages` field to relate a review to services |
| `src/cms/blocks/reviews.rs` | A block that lists reviews through a `collection` field |
| `src/cms/layouts/promo.rs` | A layout with a tagline and a block list |
| `src/cms/page_types/landing.rs` | A page type rendered in that layout |
| `src/cms/settings/announcement.rs` | A settings group: `#[settings_group]`, its own admin page, `cms.settings.announcement` (the bar in `Cms/Page.tsx`) |
| `src/app.rs` | `CmsServiceProvider` and the admin panel |
| `src/admin.rs` | The panel: `TabletopAdmin::in_memory(config).cms(site)`, the cms `BellStore`, a header with the bell, the media library on `tbtop_media` with files on the `public` disk |
| `src/routes/api.rs` | The pages API: `route.any("/cms/v1/{*path}", tbtop_cms::api::handle)` in the `api` group, throttled |
| `src/routes/web.rs` | The form submit route (`tbtop_cms::submissions::submit`, throttled) and `route.fallback(tbtop_cms::site::show)`, under the site's Inertia middleware |
| `database/seeders/` | `db:seed` loads the golden `landing` rows |
| `resources/js/` | The site's React side: `Cms/Page`, its layouts, the block catalog (the cms `ContactForm` from `@cms`); `admin.tsx` |

To try a form: in the page editor, "+ Add block" → "Contact form", save, then send it from
the page; it lands in Content → Form submissions and in the header bell. Settings →
Notifications turns on mail and Telegram (the bot token is stored encrypted); a failed
delivery shows its error and a Retry button on the submission's page.

To try the API: `cargo run -- cms:api-token --pages=1` prints a bearer once; then
`curl -H "Authorization: Bearer …" localhost:8000/api/cms/v1/pages/1`. A token with
`--parents={category id}` creates articles there (`POST /api/cms/v1/pages`).

To try collections: Content → Collections → Reviews → "New Review", tie it to a page under
"About", then add a "Reviews" block to that page and pick "Related to the page".

To try layouts: Design → Layouts → Promo, change the tagline or the Banner area's blocks,
then open About us (a landing page).

To try shared blocks: Design → Shared blocks → "New shared block", fill it, then place it
from a page's "+ Add block" tab; "Detach" turns it back into the page's own copy.

A path nothing answers lands in Content → 404 log (after the response); `cargo run --
cms:not-found:prune` deletes rows past the retention set in Settings → SEO → 404 log.

`cargo run -- cms:doctor` checks the install and the content (`--locale uk` for the report
in Ukrainian; exit 1 on an error). On an empty database, `cargo run -- cms:install` runs the
migrations, seeds English and creates the home page instead of the golden seed.

The panel has no sign-in yet, as in the admin's own Rust demo.
