# tbtop-cms for Laravel for Rust (spike)

A go/no-go spike, not a release. PHP (`src/`) stays the source of truth; the PHP golden
fixtures (`tests/Golden/fixtures`) prove the Rust side answers the same. The app that uses
these crates, and where to look at the public API, is [`../rust-demo`](../rust-demo).

| Crate | What |
|---|---|
| `crates/tbtop-cms` | Blocks, page types, layouts, the site's page props, the content store, the admin pages |
| `crates/tbtop-cms-macros` | `#[block]`, `#[field_type]`, `#[page_type]`, `#[layout]`, `#[settings_group]`, `#[collection]`: register a struct at link time |

`crates/tbtop-cms/src`, one module per feature:

| Module | What |
|---|---|
| `blocks/` | `Block`, its object-safe twin, `Input`, `ResolveContext`, the block list resolver, the built-in Hero and ContactForm; a row `{"shared": id}` renders that `tbtop_shared_blocks` row's data (loaded once per request; a missing block or a kind mismatch is skipped) |
| `page_types/` | `PageType` and the built-in `page`, `category` and `article` types |
| `layouts/` | `Layout`, the default Shell, `{key, data}` for the site |
| `forms/` | Props from a form, one rule per field kind (PHP `FormResolver`); `FieldType` for kinds with their own stored form, resolve and editor wiring (`registries.fields`), `field::<T>(s, name)` |
| `links/` | The `link` field type: `link(name)`, `ctx.resolve_link(&value)` → `{href, type, label}`, its page picker in the editor |
| `page_refs/` | The `pages` field type: `pages(name)` → `[{id, name, url}]`, a searchable multiple select in the editor |
| `media/` | The `media` field type and the library on tbtop-admin's `tbtop_media`: URLs by disk (`SiteConfig.media_disks`), `ctx.media_image` with a srcset, the page image, og:image, favicon, sitemap images |
| `collections/` | `Collection` + `#[collection]` (built in: phones, emails, socials), entries in `tbtop_entries`, the `collection` field type (all, latest, related to the page, picked by hand; `single`, `max`), loaded once per request (`ctx.collection(key)`) |
| `richtext/` | Stored richtext (Lexical) → HTML for props, → markdown for twins; HTML → nodes (`from_html`, PHP `RichtextHtmlToNodes`) |
| `markdown/` | Markdown twins: negotiation, `MarkdownContext` for `Block::to_markdown` / `PageType::to_markdown`, text helpers |
| `seo/` | The `seo` prop: templates, canonical and alternates, Open Graph, JSON-LD |
| `loader/` | Per-request batching: lookups made while a page's blocks resolve together are one store call per entity |
| `locale/` | Locale maps flattened to one locale, blank values |
| `registry/` | The registries (fillable at runtime) and link-time discovery |
| `site/` | `Site::answer()`: a page (Inertia `Cms/Page`), a 404 page, a redirect, a markdown twin, `robots.txt`, `sitemap.xml`, `llms.txt`; the route handler, breadcrumbs |
| `not_found/` | The 404 log: a miss (past the redirects) counted per locale and path after the response, scanner noise dropped (`SiteConfig.not_found_ignore`), `seo.not_found.enabled`, `cms:not-found:prune` (`seo.not_found.retention_days`; the host schedules it) |
| `redirects/` | An editor's redirect saves: PHP's checks (local `from`, allow-listed hosts, 301/302, unique per locale, not a page's path, no loop), `Site::save_redirect` |
| `settings/` | Settings as decoded JSON, `SettingsGroup` + `#[settings_group]`: stored as `{key}.{field}`, a public one is `cms.settings.{key}` on the site |
| `submissions/` | Visitor forms: `FormBlock` on a typed `Request` (`#[block(request = ..)]`), `SubmitContext::save`, `Payload` for runtime fields, the submit route (`POST /_cms/forms/{locale}/{page}/{block}`: honeypot, `authorize`, validation, the block's `handle`), `action` / `honeypotField` on a form block's props. `validation.rs` holds the workarounds for what `laravel::validation` 0.1 keeps private |
| `store/` | `ContentStore` on `laravel::db` (`SqlStore`) or in memory, the golden fixture loader |
| `notifications/` | `NotificationType` + `Channel` registries (`mail`, `telegram`, `bell` built in), `Site::notify` with the `tbtop_notification_log`, `BellStore` for the panel's bell. `submissions/notify.rs`: `form.submission` (templates, recipients from settings), delivery after the submit, `retry_submission` |
| `api/` | The pages API under `/api/cms/v1` (one handler, `tbtop_cms::api::handle`): Sanctum-shaped tokens in `personal_access_tokens`, `TokenScope` (pages, parents, trees, types, actions, field groups), list / show / create / update / publish / delete, type fields, locales, the restricted HTML a richtext takes, the 404 log and redirects (`notfound:*`, `redirects:*`; a token deletes only its own redirects), `cms:api-token` |
| `lang/` | UI strings: PHP's `resources/lang` as `lang/{en,uk}.json` (`bin/sync-lang` regenerates them), `lang/rust.json` for strings only the port has; `lang::t`, `t_with` (`:name`), `choice` (Laravel's `{0}`/`[2,*]` forms and plural rules, Ukrainian included). The admin pages speak the panel's locale (`?locale=uk` or the switcher); page titles and nav groups stay English: tbtop-admin's `Page::title` has no request context |
| `health/` | Site health: `HealthCheck`, the built-in checks (static robots.txt / llms.txt, APP_URL, session driver, default language, notification channels, unregistered block rows, broken shared references, page types, orphaned shell blocks), `Site::health(extra)`, `cms:doctor [--locale uk]` (exit 1 on an error) |
| `access/` | Who may use the panel: `tbtop_user_profiles` (keyed by the host's user id; the first admin is the owner and is never revoked), `Site::is_admin` / `grant_admin` / `revoke_admin`, `CmsGate` (the tbtop-admin `PanelGate` that `TabletopAdmin::cms(site)` installs), `cms:admin:create` / `grant` / `revoke` on `SiteConfig.users_table` (integer ids) |
| `install/` | `cms:install [--skip-migrations]` (migrations, the `SiteConfig.languages` seed, the home page, the host wiring to do) and `cms:system-pages` |
| `admin/` | On tbtop-admin (`TabletopAdmin::cms(site)`): pages and the page editor, redirects, the 404 log (create a redirect from a row, ignore, delete), collections (a tab per collection, the entry editor; the field's picker at `{panel}/entry-search`, behind the panel's sign-in), layouts (a card per layout, its own fields, each block area in the page editor's block tabs), shared blocks (a list, an editor with where each is placed; in the page editor: place one, detach to a copy, make a block shared), the form submissions inbox and a page per submission (with Retry), Site, SEO and Notifications settings, a page per settings group. Each cms table brings its own driver, so the panel's driver stays the host's |

## Field types

A field kind with its own stored form is one `FieldType`: its admin builder, the stored
value (`Stored`, deserialized), the prop (`Prop`, serialized) and, optionally, how the page
editor shows it. `link`, `richtext`, `pages`, `media` and `collection` are built in; a host adds its own without
touching the cms:

```rust
#[derive(Default)]
pub struct StarsField;

#[field_type] // KIND = "stars"; or #[field_type(kind = "rating")]
impl FieldType for StarsField {
    type Stored = u64;
    type Prop = u64;

    fn field(s: &S, name: &str) -> FieldBuilder {
        s.slider(name).into()
    }

    async fn resolve(&self, value: Option<u64>, _: &FieldBuilder, _: &ResolveContext) -> Result<u64, ResolveError> {
        Ok(value.unwrap_or(0).min(5))
    }
}

// in a block's form(): field::<StarsField>(s, "rating").label("Rating")
```

A stored value that does not deserialize, a resolve error, or a kind that is neither
registered nor a built-in admin kind logs a warning and resolves to null; the block and the
page still render. Scalar kinds (`text`, `number`, `select`, …) stay plain rules, and
`repeater` / `blocks` recurse before the registry.

## Form blocks

A form block names its Request, a `#[laravel::input]` struct, like a Laravel form request:
the fields, their rules, `transform` and `authorize` are declared once. That is all a block
needs to validate a submission and save it to the inbox:

```rust
#[laravel::input]
#[validate(anyone)]
#[derive(Serialize)]
pub struct StoreCallback {
    #[validate(required, max_length(40))]
    pub phone: String,
    #[validate(accepted)]
    #[serde(default, skip_serializing)] // checked, not kept
    pub consent: bool,
}

#[block(request = StoreCallback)] // writes `impl FormBlock` and registers it as a form
#[derive(Default)]
pub struct CallbackBlock;
```

To do more, write `impl FormBlock` yourself; `#[block]` registers the block as a form
wherever that impl is (no `as_form`):

```rust
impl FormBlock for CallbackBlock {
    type Request = StoreCallback;

    // The block's own rules, from its data. They run after the Request's, on the
    // transformed values.
    async fn rules(&self, data: &Input, _: &SubmitContext, rules: SubmitRules) -> Result<SubmitRules, SubmitError> {
        Ok(rules.field("topic", [Rule::required(), Rule::one_of(data.strings("topics"))]).label("topic", "Topic"))
    }

    async fn handle(&self, input: StoreCallback, _: &Input, ctx: &SubmitContext) -> Result<(), SubmitError> {
        let submission = ctx.save(&input).await?; // first
        Crm::dispatch(&input).await?;             // then the outside world
        submission.mark(LeadStatus::Processed).await
    }
}
```

- `ctx.save(&input)` stores what the Request serializes to, with the page, block, kind and
  locale, and returns the `Submission` (`id`, `mark`). With `FormsConfig.store = false` it
  stores nothing, and a later error shows the visitor the error (nothing to retry). Not calling it (the block keeps the lead in its own model) is allowed.
- An error before `save`: the visitor sees the generic error, nothing is kept. An error after
  it: the row is `Failed` with the error, it is logged, and the visitor sees success, so they
  do not send it twice. An admin's Retry runs `handle` again on the stored row (`save` hands
  back that row), so a field skipped on save needs `#[serde(default)]`.
- The team's notifications go out only for a saved submission whose `handle` succeeded. An
  error after `save` leaves the row `Failed` with Retry and tells the team nothing. For the
  notification to go out whatever the outside call does, handle its error in `handle`
  (log it, keep going) or put the call on a queue; an error `handle` swallows means
  `Handled`, without Retry:

  ```rust
  let submission = ctx.save(&input).await?;
  if let Err(e) = Crm::dispatch(&input).await {
      tracing::warn!(error = %e, "crm.dispatch.failed"); // no Retry for this one
  }
  submission.mark(LeadStatus::Processed).await
  ```
- A form built at runtime (a form builder by `formId`) takes `type Request = Payload` and
  names its fields in `rules`; only those fields are kept.
- Labels come from two places until `laravel::validation` exposes a Request's labels
  (below). In the visitor's errors, a Request field is named by its `#[validate(label = ..)]`
  (else its field name: "The name field is required."); `SubmitRules::label` names only the
  block's own rules. In the inbox, the labels the block's `rules` set, then `field_labels`
  over them (translations). A Request field labelled in both places:

  ```rust
  #[laravel::input]
  #[validate(anyone)]
  #[derive(Serialize)]
  pub struct StoreCallback {
      #[validate(required, label = "Your name")] // "The Your name field is required."
      pub name: String,
      #[validate(required, label = "Call time")]
      pub call_time: String,
  }

  impl FormBlock for CallbackBlock {
      type Request = StoreCallback;

      async fn rules(&self, _: &Input, _: &SubmitContext, rules: SubmitRules) -> Result<SubmitRules, SubmitError> {
          // The inbox's column names; the errors above stay the Request's.
          Ok(rules.label("name", "Your name").label("call_time", "Call time"))
      }
  }
  ```
- The React side: `useCmsForm(props, initial)` from `@cms` posts to `action` with the
  honeypot, and gives `field(name)` (text), `checkbox(name)` (a boolean), `errors`, `formError`, `processing` and `isSent`;
  `ContactForm` is built on it.

Validation: the Request goes through `request.validate::<T>()` (`authorize` → 403,
decoding, `transform`, its rules) as in any handler; the block's `rules` then run on the
submitted values with the Request's fields as it transformed them, and both errors are shown
together. Workarounds until `laravel::validation` exposes them (`submissions/validation.rs`):
a Request's labels and field names cannot be read from `Rules`, and the block's rules run
through `Rules::validate` without the request (rules that read the request, such as `unique`
with `ignore = user`, cannot be block rules).

```bash
cargo test --workspace      # registries, field types, links, redirects, settings, notifications, form blocks, the API, golden blog (18 + 4 forms + 6 API) and closed-site (6) parity
cd ../rust-demo && cargo test   # golden landing parity (en, uk)
```

The blog golden test (`crates/tbtop-cms/tests/golden_blog.rs`) replays every page, file and
redirect case of `tests/Golden/fixtures/blog`: status, `Link` / `X-Robots-Tag` /
`Location`, and the props or body. `golden_forms.rs` replays its form cases: a valid submit
(the stored row, after delivery) and an invalid one (the 422 errors). `golden_api.rs` replays
the API cases: the token, locales, the list, one page, the article type's fields and a create
(its page and slug rows); `preview_url` is null on the Rust side (no signed preview yet).

## Not ported in the spike

Notification templates edited in the admin, the merchant's SMTP settings (mail uses the
app's mailer), test sends and the Telegram invite flow, per-admin bells (one panel-wide
bell until the panel has users), forms addressed by name (`HasForm`), submission comments, in the API: media upload, the token's user (no users yet: no admin check, revisions, audit or
`created_by`), the auto redirect on a slug change; host-declared
system pages, the contacts props and llms.txt lines the built-in collections feed, the
layout cache, canonical overrides, `{date}` in title templates, the empty-archive filter, paged archives, previews, the `tbtop-cms.seo.*` config
keys (settings only), `robots.txt` config and extensions, UI string localization (en/uk
strings are inline); in the editor: slugs, revisions, locking, subtypes, link shape validation on save; in settings: the SEO identity, integrations and IndexNow
tabs; the audit of 404 log and redirect changes.

Dropped on purpose (agreed): `cms.layout` (pre-layouts block lists) and the
`site.contacts.*` lists in `cms.settings`.
