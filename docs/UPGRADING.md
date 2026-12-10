# Upgrading

## tbtop/admin 0.9.2

`tbtop/cms` now requires `tbtop/admin` `^0.9.2` and `@tbtop/inertia-admin`
`^0.9.2`. Bump both together:

```bash
composer require tbtop/admin:^0.9.2 -W
npm install @tbtop/inertia-admin@^0.9.2
```

Admin 0.9.2 adds an `in` rule to every field with static options, so a value
outside them is a 422 validation error: a shared block of an unregistered
kind, or a dashboard chart `?period=` that is not one of its options, no
longer falls back silently.

## Layout admin pages renamed

The block-area editor `LayoutEditPage` is now `LayoutAreaEditPage`
(config `tbtop-cms.admin.pages.layout_area_edit`, route
`tbtop.cms.layout-area-edit-page`, path unchanged `layout/{slot}/edit`).
`LayoutEditPage` (config `layout_edit`, path `layout/{layout}`) is now the
page of one layout: its block areas and its fields. A host that overrode
`admin.pages.layout_edit` with a subclass of the area editor moves it to
`layout_area_edit`.

## The default Shell has fixed fields

`DefaultShell` now has `header_links`, `footer_links` and `copyright`
instead of the `header`/`footer` blocks fields, and the stock
`@cms/CmsPage` draws them. The `shell.header`/`shell.footer` rows are kept
but no longer rendered: to keep them, declare `Blocks::make('header')` and
`Blocks::make('footer')` on your own Shell (layouts.md, "Upgrading from
slots"). `cms:doctor` warns (`orphaned_shell_blocks`) while such a row holds
blocks your Shell does not render. `Tbtop\Cms\Layout\Slots` is removed; write `'shell.header'`.

## Blocks have no placements

`Block::placements()`, `Tbtop\Cms\Block\Placement`,
`BlockRegistry::forPlacement()`/`forPlacements()`, the `$placement` argument
of `BlockContent::make()` and `Blocks::placement()` are gone. Every
registered block is offered on every page and in every `blocks` field, and
`cms:blocks:types` asks a component of every one. Delete your
`placements()` overrides (with `#[\Override]` they no longer compile). What
was a type-only block belongs to that type's layout or fields; a site-wide
one (navigation, logo) to the Shell's fields.

## 0.10.0: Laravel 12 or 13 and tbtop/admin 0.8.1

`tbtop/cms` now requires `tbtop/admin` `^0.8.1`, which dropped Laravel 11, so
the package needs Laravel 12 or 13. Upgrade Laravel first, then bump both
packages together:

```bash
composer require tbtop/cms:^0.10 tbtop/admin:^0.8.1 -W
npm install @tbtop/inertia-admin@^0.8.1
```

Read `tbtop/admin`'s UPGRADE.md (0.7 → 0.8) for its own host steps.

Node hosts: `@tbtop/cms` 0.10.0 is its first npm release and needs
`@tbtop/admin` `^0.8.1` from npm (a peer dependency). A host that built the
admin from the tbtop repo or a tarball switches to the registry packages:

```bash
npm install @tbtop/cms@^0.10 @tbtop/admin@^0.8.1
```

## Table names now use the `tbtop_` prefix

All package tables have been renamed to a single `tbtop_` prefix, for example
`pages` → `tbtop_pages` and `cms_user_profiles` → `tbtop_user_profiles`. See
`CmsServiceProvider::configurePackage()` for the full migration list and each
`create_*_table` migration for its old/new name.

Existing installs: just run

```bash
php artisan migrate
```

The new `2026_01_01_000000_update_tables_add_tbtop_prefix_table` migration
renames each existing table to its `tbtop_`-prefixed name in place — data is
preserved, no manual steps required. A fresh install has nothing to rename:
the `create_*_table` migrations already create the tables under their new
names directly, so this migration is a no-op there.

Note: `Schema::rename()` does not rename a table's auto-generated index and
constraint names (e.g. an index created as `pages_type_index` stays named
that way after the table becomes `tbtop_pages`). This is left as-is on
upgraded databases — nothing in the package references index names by
string, so it's cosmetic only.

## `BlockRegistry` and `PageTypeRegistry` are now extendable from packages

Both registries gain a static `extend(callable $extension): void`. A package
that ships its own blocks or page types calls it with a callable returning
the classes to register, typically from its service provider's `register()`:

```php
BlockRegistry::extend(fn (): array => [ProductGallery::class, ProductBuyBox::class]);
PageTypeRegistry::extend(fn (): array => [ProductType::class]);
```

The callable is invoked once, lazily, the first time the registry is used
(`get()`/`has()`/`all()`/`kinds()`/`keys()`) — never at `extend()` time — so
provider boot order doesn't matter. Call `extend()` before that first use;
once a registry singleton has booted, a later `extend()` call is stored but
never read. Tests get `BlockRegistry::flushExtensions()` /
`PageTypeRegistry::flushExtensions()` for isolation between cases.

## `BlockContentField` moved to `Admin\Fields\BlockContent`

`Tbtop\Cms\Admin\Pages\Support\BlockContentField` is now
`Tbtop\Cms\Admin\Fields\BlockContent`, a public API for any host that needs
the block-content editor field outside cms's own page/layout forms.
`make()`, `toEnvelope()` and `toRows()` keep their existing behavior;
`make()` gains an optional `$name` parameter (default `'content'`) to mount
the repeater under a different form field. There is no compatibility shim —
update any reference to the old class name.

## Page subtypes and type fields

`PageTypeInterface` gains `base(): string`, `fields(S $s): list<Field>`,
`resolveFields(array $input, ResolveContext $ctx): array`,
`backReferences(): array` and `childSubtype(): ?string`; `BasePageType`
returns the type's own key, `[]`, a `FormResolver` pass over `fields()`,
`[]` and `null`, so a type extending it is unaffected. A host implementing
the interface directly must add the five methods.

`tbtop_pages` gains `subtype` (nullable string) and `fields` (JSON). A type
whose `base()` is another type's key is a **subtype**: pages of it store
the base in `type` and the subtype key in `subtype`; tree rules come from
the base. Its `fields()` show on the General tab and ship as `page.fields`
(and `ResolveContext::field()`); `page.subtype` ships next to `page.type`.
`placements()` may name a subtype key.

The editor form names a base field `field_{name}` and a subtype field
`field_{subtype}__{name}` (it used to be `field_{name}` for both); the
stored `fields` keys are the bare names either way. A host test or script
that posts the page editor form, or reads its validation errors, by a
subtype field's name must switch to the new one. A field name the subtype
shares with its base is the subtype's: its declaration validates, saves
and resolves the one value.

The migration `2026_10_06_000000_add_subtype_and_fields_to_pages_table`
adds the columns and, for every type registered when it runs with
`base() !== key()`, moves pages from `type = <subtype>` to
`type = <base>, subtype = <subtype>` — so **register your subtype classes
before running it**. It also strips the `owner` key from content rows. It
does not move the data of a former "general" type block into `fields`: the
package no longer knows which kinds were general where. Those rows stay in
`content` as ordinary blocks; copy their `data` into `fields` and drop the
rows in your own migration.

**A block that is placeable nowhere needs no component.** `cms:blocks:types`
skips a block whose `placements()` is `[]` and requires a component file for
every other one. See pages.md, "Subtypes and type fields".

## Pages can be backed by a source (source-backed page types)

`tbtop_pages` gains one nullable column, `source_id` (indexed together with
the existing `type` column — the page's own `type` already identifies which
kind of source it is, so there is no separate `source_type` column), plus
three new `PageTypeInterface` methods:

```php
public function isSourceBacked(): bool;
public function source(Page $page): ?object;
public function template(Page $page): ?array;
```

`Tbtop\Cms\Page\Types\BasePageType` implements `isSourceBacked()` as
`false` and `source()`/`template()` as `null`, so `PageType`, `CategoryType`,
`ArticleType` and any host type that already extends it keep working
unchanged — the interface growth is backward compatible. A host type that
implements `PageTypeInterface` directly (without extending `BasePageType`)
must add the three methods itself.

A type opts into being source-backed by returning `true` from
`isSourceBacked()` and loading its domain object from `(type, source_id)`
in `source()` — the type already knows what kind of source it loads.
`PageTypeRegistry` gains `isSourceBacked(string $key): bool` and
`sourceBackedKeys(): list<string>` to query this without a `Page` instance.

On the frontend, `page.content === null` now means "render the type's
template": `PageController` calls `$type->template($page)` when content is
null, and passes the resolved `source()` through to every block via a new
`ResolveContext::$source` property (`BlockContentResolver::resolve()` gains
a matching `?object $source` parameter, appended last so existing positional
callers are unaffected). A source-backed page whose `source()` resolves to
`null` (the underlying record was deleted or is unpublished) 404s exactly
like an unpublished page.

In the page editor, a source-backed page shows a read-only "Source" card
(type, source_id, and the source's string form when it is `Stringable`)
instead of the type select, and hides block editing entirely — `content` is
left untouched on save, so it stays `null` and keeps rendering the template.
The create form and the edit sidebar's type select both exclude
source-backed types: creating or retyping one by hand is rejected server-side
too, a host that syncs pages from another source owns that.

## Notification type and channel registry

A host that has never touched notification settings needs no changes:
`form.submission` (the contact-form fan-out) keeps its original bell-only
behavior. A host that *had* enabled mail or Telegram for form submissions
needs one step — see "Merchant-editable templates and per-type channel
lists" further below, which also covers this in full. Run

```bash
php artisan migrate
```

for the new `tbtop_notification_log` table (one row per channel delivery
attempt: type, channel, recipient, locale, status, error, sent_at).

This is for a host or package that wants to send its own notifications
through the same infrastructure instead of calling Laravel's notification
system directly.

**Register a channel** — a delivery mechanism (SMS, a webhook, a push
service) implementing `Tbtop\Cms\Notifications\Contracts\Channel`:

```php
use Tbtop\Cms\Notifications\Notifications;

Notifications::channel(MyChannel::class);
```

**Register a type** — what gets sent, to whom, and with which templates:

```php
use Tbtop\Cms\Notifications\{Audience, Format, Notifications, TypeDefinition};

Notifications::type(
    TypeDefinition::make('order.placed')
        ->label('Order placed')
        ->group('orders')
        ->payload(OrderPlacedPayload::class)          // readonly DTO; public props become template variables
        ->templates([
            Format::Html->value => 'orders::notifications.placed.html',
            Format::Short->value => 'orders::notifications.placed.short',
        ])
        ->audiences([Audience::Customer, Audience::Staff])
        ->defaultChannels(['mail']),                  // merchant can add more from NotificationSettingsPage later
);
```

**Send** — from a domain event listener, once you have the recipients:

```php
use Tbtop\Cms\Notifications\{Audience, Notifications, Recipient};

$deliveries = Notifications::send('order.placed', new OrderPlacedPayload($order), [
    new Recipient(Audience::Customer, $order->locale, email: $order->email),
]);

foreach ($deliveries as $delivery) {
    if ($delivery->failed()) {
        // $delivery->channel, $delivery->recipient, $delivery->error
    }
}
```

`Notifications::send()` is synchronous: it renders and delivers to every
enabled, supporting channel for every recipient, writes a
`tbtop_notification_log` row and dispatches `NotificationSent` or
`NotificationFailed` per delivery, and only returns once every one of those
has happened. One channel throwing does not stop the others — it's logged
as failed and the rest still run. This is deliberate: a caller that needs
the outcome (did it send? what failed?) can't get that from a call that
returns before delivery happens. If you don't need the outcome and want the
call off the request/response path, run it from a queued job or listener
yourself — `send()` will not queue it for you.

It returns one `Delivery` per attempted (recipient, channel) pair, in
dispatch order, each carrying the channel key, the recipient, a `Sent` or
`Failed` status and the error. Use that return value to decide your own
state — do not reconstruct it by querying `tbtop_notification_log`: the log
is shared by every concurrent request and has no column tying a row to the
entity that triggered the send, so a window query there will pick up another
caller's failures.

## Merchant-editable templates and per-type channel lists

Run

```bash
php artisan migrate
```

for the new `tbtop_notification_templates` table (one row per merchant
override: type, format, locale, subject, body — unique on
`(type, format, locale)`).

**`TemplateStore` is now database-backed.** `NullTemplateStore` (the
package's previous default binding, which always returned `null`) is
removed; `Tbtop\Cms\Notifications\Contracts\TemplateStore` is now bound to
`Tbtop\Cms\Notifications\Support\DatabaseTemplateStore`. A host that had
rebound `TemplateStore` to its own implementation keeps working unchanged —
the contract itself did not change. A host that referenced
`Tbtop\Cms\Notifications\Support\NullTemplateStore` by class name (e.g. in a
container binding or a test) must drop that reference; the class no longer
exists.

**`form.submission`'s legacy enabled flags are no longer read.**
`notifications.mail.enabled` and `notifications.telegram.enabled` — the flat
toggles `NotificationSettingsPage` used to write — are no longer consulted
anywhere in `src/`. `form.submission` now resolves mail/telegram/bell
participation the same way every other registered type does: from
`Notifications::enabledChannels('form.submission')`, i.e.
`notifications.form.submission.channels` in `Settings`, falling back to the
type's registered default (`['bell']`) when unset. **A host that never
touched notification settings keeps bell-only delivery** — the same
behavior a fresh install always had. A host that relied on
`notifications.mail.enabled` / `notifications.telegram.enabled` being `true`
to get mail/Telegram delivery on form submissions must carry that opt-in
over explicitly, e.g. from a migration or `AppServiceProvider::boot()`:

```php
app(\Tbtop\Cms\Settings\Settings::class)->set(
    'notifications.form.submission.channels',
    ['bell', 'mail'], // add 'telegram' too if it was enabled
);
```

The old `notifications.mail.enabled` / `notifications.telegram.enabled` rows
may stay in `tbtop_settings` — they're simply unused now, no migration
removes them.

**The settings page now generates per-type UI from the registry.**
`NotificationSettingsPage` shows a "Channels" tab (mail transport, Telegram
transport — unchanged) plus one tab per registered type's `group()`, each
type getting a channel checkbox list (offering only channels whose format it
has a template for) and, for owner admins only (`is_owner` on
`tbtop_user_profiles`), a Blade template editor per format/locale with a
reset-to-built-in action. A non-owner admin sees the channel checkboxes but
no template fields.

## Site contacts are the only source of the identity's telephone, email and profile links

The SEO settings → *Identity* tab no longer has telephone, email or profile
link (sameAs) fields, and the `seo.identity.telephone`,
`seo.identity.email` and `seo.identity.same_as` settings keys are gone. The
identity JSON-LD takes the first phone, the first email and every social
link from Site settings → *Contacts* (`site.contacts.phones`,
`site.contacts.emails`, `site.contacts.socials`, read via
`Tbtop\Cms\Settings\SiteContacts`).

Run `php artisan migrate`. The `2026_10_07_000001_move_identity_contacts_to_site_contacts`
migration copies each legacy identity value into the matching contacts list
when that list has no entry yet, then deletes the identity key. Where both
were set, the contacts value is kept and the identity value is dropped. A
moved profile link gets a label and name derived from its host
(`https://www.facebook.com/acme` → label `facebook`, name `facebook.com`);
rename them on the Contacts tab. Non-URL profile entries are not moved and
are dropped with the old key. The migration has no `down()` restore.

A host that writes these keys from code (a seeder, a migration) writes the
`site.contacts.*` lists instead; a value written to the old keys is no longer
read.

## "Make shared" needs the design ability

With `tbtop-cms.roles` on, the page editor's "Make shared" action (`pageBlockShare_{id}`) is shown and accepted (otherwise 403) only when `tbtop-cms.design` allows; with roles off nothing changes.

## Blocks without their own `resolve()` now get form-resolved props (#238)

`Block::resolve()` used to return its input unchanged. The default now runs
`Block\Support\FormResolver` over the block's `form()`, so a host block that
does not override `resolve()` hands its React component different props:

- a `media` field ships the media **URL**, not the stored id (`->multiple()`:
  a list of URLs of media that still exist);
- a `link` field ships `{href, type, label}` with `href` the resolved path or
  URL, not the stored `{type, value, label}`;
- a translatable field is a plain string in the current locale (it already
  was, flattened before `resolve()`), but a blank one is now `null`, not `''`;
- every text-like value is trimmed and blank becomes `null`; numbers are
  floats, booleans `bool`, repeater rows with no filled field are dropped;
- **a key in the stored data with no field in `form()` is dropped** — data a
  block kept outside its form (seeded, imported) no longer reaches the client.

`cms:blocks:types` types such a block from the same rules instead of the
permissive `z.record()` fallback. To keep the old pass-through for a block,
override `resolve()`:

```php
/** @return array<string, mixed> */
public function resolve(array $input, ResolveContext $ctx): array
{
    return $input;
}
```

Blocks with their own `resolve()` are unaffected.

## A block that cannot render is skipped; the editor lists it under Problem blocks

A content row whose kind is no longer registered, or whose `shared` pointer
leads to a missing shared block or one of another kind, is skipped by the
site: no element in `render`, no entry in `cms.layout`, nothing in the log —
in preview too. Its data stays in `content` untouched, and the page and
layout editors list it under **Problem blocks (N)** with the reason, the
saved data and a "Delete row" action; such a row no longer gets a tab. A
`resolve()` that throws drops its block as well and is still logged as
`block.resolve_failed`. `blocks.strict` throws exactly as before.

`render` stays `{root, elements}` and a `cms.layout` slot item stays
`{id, kind, props}`. Hosts render pages and layout slots through
`@cms/CmsRenderer` (`showErrors={isPreview || cms.debug}`): a block with no
component, props failing its catalog schema or a component that throws
renders nothing, and `showErrors` only adds a developer `console.error`
line. `cms:doctor` gains `unregistered_block_rows` next to
`broken_shared_references`.

## `page.fields` is always a JSON object

It used to serialise as `[]` when empty. It is now always an object — `{}`
when empty. Code that checked `Array.isArray(...)` or `.length` on it reads
it as a map instead (`Object.keys(...).length`).

## Page texts fall back to the default language when blank

`page.name`, `page.title`, `page.heading` and `page.summary` (page props and
error-page props), breadcrumb labels, the meta title/description and the
JSON-LD names now follow the rule `page.body` already did: this locale, then
the site's default language, then `null`. A translation saved as `''` or
whitespace counts as missing. Before, a blank translation shipped `''`, and
a missing one fell back to `app.fallback_locale` rather than the default
language. The four page props are typed `string | null`.

## Only the admin manager edits or revokes other admins

The Users page used to let any admin edit (name, email, password) or revoke
any other admin except the owner. Now only the **admin manager** can: the
owner, plus, when `tbtop-cms.roles` is on, users the host gives the new gate
`tbtop-cms.admins` (`CmsAbilities::ADMINS`; not part of `CmsAbilities::ALL`,
and read only on top of `tbtop-cms.users`). Every admin still edits their own
row and rows without CMS access, and grants access to those. The owner
therefore gains a privilege: managing other admins, next to editing
notification template overrides. Granting `tbtop-cms.admins` gives control of
other admin accounts; give it only to people you would make owner.

**`CmsAdmin` hosts.** The list cannot tell admins apart, so Edit shows on
every row except the owner's (the list now reads the real `is_owner` in this
mode too). Editing a row whose `canAccessCmsAdmin()` is true is refused with
"You can't edit this user." unless the actor is the owner or, with roles on,
holds `tbtop-cms.admins`. Without an owner and with roles off, admins can
edit only themselves and non-admin rows.

## The media API follows section abilities when roles are on

With `tbtop-cms.roles` on, tbtop/admin's media API (`api/media/*`) is now
gated by `AuthorizeMediaApi`: listing, viewing, downloading, uploading,
importing and creating folders needs any of `tbtop-cms.media`, `.pages`,
`.settings` or `.design`; editing, replacing and deleting files, and renaming
or deleting folders, needs `tbtop-cms.media`. A host page of its own with a
media field must be used by people who hold one of those four abilities, or
its picker gets 403. With roles off nothing changes.

## A retried submission whose handler throws stays failed

`SubmissionRetrier::retry()` now follows the first-submit rule: if the
block's `handleSubmit()` throws again, the row stays `Failed` with the
handler's error, `handled_at` stays null and no notification is sent (it
used to send the fan-out and end `Handled`). `SubmissionNotifier::notifyClaimed()`
is replaced by `deliver()`, which returns the channel errors and leaves the
claim to its caller.

## A notification template that fails to render is a failed delivery, not an exception

`Notifications::send()` no longer throws when a template throws while
rendering. That (recipient, channel) pair is recorded like a channel that
threw: a `Failed` row in `tbtop_notification_log`, a `Failed` `Delivery` in
the return value and a `NotificationFailed` event, plus an error-level
`notifications.template_render_failed` log entry. The other pairs still run.
Templates are picked by format, so one broken view fails every channel of that
format.

- **`NotificationFailed` has a new source.** A listener now hears render
  failures too. `NotificationFailed` and `Delivery` gain a trailing optional
  `DeliveryStage $stage` (`Tbtop\Cms\Notifications\DeliveryStage`: `Render`
  or `Send`, default `Send`). Positional construction stays compatible.
- **Queued senders stop retrying render errors.** A queued listener that
  calls `send()` (for example a shop's `SendsOrderNotification`) used to
  fail on a render error and be retried by the queue. Its job now completes
  with `Failed` log rows instead. A template error is deterministic; the
  retry never fixed it.
- `NotificationChannelDriver::recordFailure()` is new and public; it is how
  `send()` writes a render failure.
- A form submission's `error` names a render failure with the new key
  `tbtop-cms::notifications.errors.render` (`Couldn't render the :channel
  notification: :error`), using the short channel names in
  `tbtop-cms::notifications.channels.{mail,telegram,bell}`. Identical errors
  are written once.
- Any other exception after a submission is claimed (in `notify()` or
  anywhere in `retry()`) now ends the row `Failed` with the exception's
  message instead of leaving it `Processing`. It is reported through
  `report()` unchanged, with `submission_id` in Laravel's `Context` while
  it is reported, and not rethrown, so the admin retry shows an error toast
  instead of a 500.

## Breadcrumbs leave out ancestors that are not live

`Breadcrumbs::forPage()` and `ancestors()` — and with them
`Cms::breadcrumbs()`, the `breadcrumbs` Inertia prop, the JSON-LD
`BreadcrumbList`, `{parent}` in SEO templates, the admin SERP/OG previews,
`SeoChecklist` and `SeoAudit` — no longer include a draft, scheduled or
expired ancestor, or a non-live site root. The page itself is never left out;
fewer than two crumbs after the filter still gives `[]`. The page stays
reachable and in the sitemap as before; `AncestorChain` is unchanged.

## The preview link covers every locale with a slug

The editor's **Preview link** modal shows one field per frontend-active
locale with a saved slug (`previewUrl_{locale}`, labelled with the language
name) instead of a single default-locale `previewUrl`; **Copy** copies the
first. With no slug it shows `tbtop-cms::pages.preview.no_slug` and nothing to
copy, instead of a link to the home page. Error pages no longer get the
action.

## `backReferences()` is replaced by `Cms::referencedBy()`

`PageTypeInterface::backReferences()` and its `BasePageType` default are
removed: the package no longer adds reverse lists to `page.fields` after the
type's `resolveFields()`, where a list silently replaced a computed key of
the same name. Move each entry into the type's own `resolveFields()`:

```php
// before
public function backReferences(): array
{
    return ['specialists' => ['field' => 'services', 'from' => 'specialist']];
}

// after — same key, same {id, name, url} list
/** @return array{specialists: list<array{id: string, name: string, url: string}>} */
public function resolveFields(array $input, ResolveContext $ctx): array
{
    return [
        ...parent::resolveFields($input, $ctx),
        'specialists' => Cms::referencedByLinks($ctx->page, 'services', 'specialist'),
    ];
}
```

`Cms::referencedBy()` returns the `Page` models for richer entries. The
`pages` field, the `tbtop_page_refs` index and `cms:page-refs:rebuild` are
unchanged. `cms:doctor` drops the `page_field_collisions` check: remove its
`tbtop-cms::health.checks.page_field_collisions.*` keys from lang overrides.
Add the `@return` shape above, or `cms:blocks:types` types the variant's
`fields` as a `z.looseObject`.

## `PageSlugWriter::sync()` returns `bool`

`PageSlugWriter::sync(Page $page, array $slugOverrides = [])` now returns
whether any of the page's own slug rows changed, instead of `void`. A caller
that ignores the result needs no change; a subclass that overrides `sync()`
must declare `: bool`. A save that changes only a slug (no column) now raises
`PageSaved`, so the content cache and sitemap pick up the new path.

## A notification's rendered subject is plain text

`TemplateRenderer::render()` now decodes HTML entities in the subject once,
so `Rendered::$subject` reaches every channel as plain text (`Tom & "Jerry's"`,
not `Tom &amp; &quot;Jerry&#039;s&quot;`). A host channel that decoded the
subject itself drops that step, or a literal `&amp;` in the payload would be
decoded twice; one that puts the subject into HTML escapes it. The body is
unchanged.

## The page `title` field moved to the SEO tab's meta title

The page editor's General tab no longer has a *Title* field, and the create
dialog no longer asks for one: the browser-tab title is edited only as the SEO
tab's *Meta title* (`seo.title`). `heading` (the H1) stays on the General tab.
Saving a page leaves a stored `title` as it is, and a new page gets none (the
create dialog used to fill it from the name).

Run `php artisan migrate`: `2026_10_26_000000_copy_page_title_to_seo_title`
copies each locale's non-blank `title` into `seo.title` where that locale's
`seo.title` is empty. A filled `seo.title` is never overwritten. Without it, a
page whose title differed from its name keeps rendering that title, but the
editor cannot see or change it outside the SEO tab placeholder. Its `down()`
is a no-op: a copy cannot be told apart from a meta title typed by hand, and
it renders the same `<title>` either way.

The `title` column, the model attribute and the `page.title` prop stay for
now and are **deprecated**, to be removed in a later release. `title` still
feeds the meta title when `seo.title` is empty, so output does not change.
A host that reads `page.title` switches to `page.heading` for the H1 or the
`seo` prop's `title` for the browser-tab title; a host that writes `title`
from its own code (an import, a seeder) writes `seo.title` instead.

## Regenerate media variants for `srcset` (tbtop/admin 0.7.2)

This release requires tbtop/admin `^0.7.2`, whose default
`tbtop-admin.media.profiles` add three width-only webp variants next to
`thumb`: `sm` (640), `md` (1024) and `lg` (1600). New uploads get them
automatically. Media uploaded before the upgrade has only `thumb`, so
`ResolveContext::mediaImage()` returns a `srcset` of that one small
candidate plus the original. Build the missing variants once:

```bash
php artisan tbtop:media-regenerate
```

It writes only the variants a media item lacks; `--force` rebuilds existing
ones after a profile changes size or format. A host that publishes
`config/tbtop-admin.php` keeps its own `media.profiles` and gets none of the
new defaults: add `sm`/`md`/`lg` there first if it wants them.

## An optional pages API under `/api/cms/v1`

Nothing changes until a host turns it on: `tbtop-cms.api.enabled`
(`TBTOP_CMS_API`) defaults to `false`, and `laravel/sanctum` is suggested,
not required. To use it: `composer require laravel/sanctum`, publish and run
its migration, add `Laravel\Sanctum\HasApiTokens` to the user model, set
`TBTOP_CMS_API=true`, then issue a token with
`php artisan cms:api-token <email> --parents=<category ids>`
(docs/host/ai/api.md). The token's user is a full CMS admin: create a
dedicated one with `cms:admin:create`, discard the random password it prints,
and never sign in as it. A published `config/tbtop-cms.php` needs the `api`
key only to change the env-driven default. The package adds an auth guard
`cms-api` unless the host defines one by that name, and `cms:doctor` gains the
`pages_api` check: a lang override of `tbtop-cms::health.checks.*` may add
its keys.

## Collections; Phones, Emails and Socials take over the site contacts

Records that are not pages — reviews, team, vacancies — are now
**collections** (`docs/host/ai/collections.md`): a `Collection` class listed
in `config('tbtop-cms.collections')`, entries in the new `tbtop_entries`
table, a `collection` block field and `Cms::collection()`. The admin shows
every collection on one Collections page, a tab each.

Three collections are built in, and they replace Site settings → Contacts:
**Phones**, **Emails** and **Social links**, one entry per former row. The
SEO identity's address, opening hours and coordinates stay in SEO settings.

Run `php artisan migrate`. `2026_10_28_000000_create_entries_table` creates the
table; `2026_10_28_000001_move_contacts_to_collections` turns each row of
`site.contacts.phones`, `site.contacts.emails` and `site.contacts.socials`
into a published entry, in order, then deletes that key. A collection that
already has entries is left alone, its settings key included: it is no longer
read, so remove it by hand once the entries match.

What changes for a host:

1. **`SiteContacts` reads the collections.** `phones()`, `emails()` and
   `socials()` keep their return shapes (and gain an optional `$locale`).
   Its constructor now takes `CollectionEntries`: resolve it from the
   container rather than `new SiteContacts($settings)`.
2. **`cms.settings` still carries `site.contacts.phones/emails/socials`**,
   built from the collections in the old row shapes.
3. **A published `admin.pages` config needs two more slots**,
   `collection_entries` => `CollectionEntriesPage::class` and
   `collection_entry_edit` => `CollectionEntryEditPage::class`. Without them
   there is no Collections page and no menu item for it.
4. **Import the admin blocks module** (`resources/js/cms/admin/blocks.ts`),
   as for the `link` field: it now also registers `collectionFieldClient`,
   the editor of the `collection` field.

## Page types: `listedInAll()` and `archiveOf()` (tags and category archives)

`PageTypeInterface` gains two methods, `listedInAll(): bool` and
`archiveOf(): ?string`. `BasePageType` answers `true` and `null`, so a type
extending it needs nothing. **A type that implements the interface directly
must add both, or it fails at load.** `listedInAll()` false keeps the type off
the Pages "All" tab; `archiveOf()` names the `pages` field the type is an
archive of, and such a page stays noindex and out of the sitemap while no live
page picks it. Tags as pages and the paged archive helpers
(`Cms::referencedByPaged()`, `childrenPaged()`, …) are in
`docs/host/ai/recipes.md`, "Tags and category archives".

## `llms.txt` and the robots.txt `Content-Signal`

`GET /llms.txt` is a new route, off until the editor turns it on in SEO
settings → *For AI* (404 until then, and while indexing is off). A host that
serves its own `/llms.txt` sets `tbtop-cms.seo.llms_txt.enabled` to `false`;
a static `public/llms.txt` shadows the route, and the `llms_txt` health check
warns about it. A published `seo` config section without `llms_txt` keys gets
the inline defaults.

Every frontend locale other than the default also gets its own file at
`/{locale}/llms.txt` (`/uk/llms.txt`). The default locale's prefixed path
(`/en/llms.txt` when `en` is the default) 301s to `/llms.txt`, like its pages.
The *For AI* switch, indexing and `tbtop-cms.seo.llms_txt.enabled` turn these
files off together with `/llms.txt`. While llms.txt is on, HTML pages send
`Link: <…/llms.txt>; rel="describedby"` for their locale's file.

`Content-Signal` is now a robots.txt directive the site writes itself (off by
default, same tab): a `seo.robots_extra` line starting with it is dropped on
render and refused on the next save. A site that already had such a line in
`seo.robots_extra` moves it to SEO settings → *For AI* before upgrading, or
robots.txt loses it. `RobotsTxt` takes a `ContentSignals` in
its constructor: resolve it from the container rather than with `new`.

## Markdown versions of pages for AI agents

While the editor has it on (SEO settings → *For AI*, off by default), every
live, indexable page also answers as markdown at its path plus `.md`
(`/about.md`, `/index.md` for the home page) and to a request whose `Accept`
ranks `text/markdown` above `text/html`. HTML answers gain `Vary: Accept` and a
`Link` header to the markdown version; llms.txt links the `.md` versions while
markdown is on. A host that never wants it sets
`tbtop-cms.seo.markdown.enabled` to `false`; a published `seo` config section
without the key gets the inline default.

`PageTypeInterface` gains `toMarkdown(Page $page, MarkdownContext $ctx):
?string`, appended after the page's blocks. `BasePageType` implements it (a
type that allows children lists its live children), so a type extending it
needs nothing. **A type that implements the interface directly must add it, or
it fails at load.** `Block::toMarkdown()` is optional: the default renders the
block's translatable fields, and `''` leaves a block out. Details are in
`docs/host/ai/seo.md`.

## The pages API is rate limited

Every `/api/cms/v1` route now runs Laravel's `throttle` with
`tbtop-cms.api.throttle` (default `'60,1'`, 60 requests a minute per token
user; `''` turns it off). An integration that calls more often raises the
limit there. A published `config/tbtop-cms.php` without the key gets the
default.

## The fallback error page shows its heading

With no published 404/500 page in the database, the response carries an empty
block spec and only `page.heading`. The package's `CmsPage.tsx` now renders
that heading as an `<h1>` when `page.id` is `null`; a host with its own copy of
`CmsPage.tsx` adds the same branch, or its fallback error pages stay blank.

## Upgrading from `main` to this release (checklist)

The sections above cover each change in depth; this is what a host does by
hand, in order.

1. **Page types that implement `PageTypeInterface` directly** add the five
   methods listed under "Page subtypes and type fields" — before migrating:
   the subtype migration reads the page-type registry, which fails on a
   class missing them. Types extending `BasePageType` need nothing.
2. **Run `php artisan migrate`.** New migrations, in order:
   `2026_10_03_000002_create_shared_blocks_table`,
   `2026_10_06_000000_add_subtype_and_fields_to_pages_table`,
   `2026_10_07_000000_add_lock_version_to_shared_blocks_table`,
   `2026_10_07_000001_move_identity_contacts_to_site_contacts`,
   `2026_10_07_000002_create_page_refs_table`,
   `2026_10_26_000000_copy_page_title_to_seo_title`. Register host page-type
   classes (`PageTypeRegistry::extend()` or config) before migrating: the
   subtype migration reads the registry. Rolling back is lossy:
   - `move_identity_contacts_to_site_contacts` has an empty `down()`; the
     old `seo.identity.*` keys are not restored.
   - `copy_page_title_to_seo_title` has an empty `down()`; the copied
     `seo.title` values stay (they render the same `<title>`).
   - `add_subtype_and_fields` `down()` moves each subtype page back to
     `type = <subtype>`, then drops the `subtype` and `fields` columns, so
     every stored `fields` value is lost.
   - Dropping `tbtop_shared_blocks` (`create_shared_blocks` `down()`)
     empties every block that points at one: those rows hold only
     `shared: <id>` and become Problem blocks.
3. **Run `php artisan cms:page-refs:rebuild` once** if any page type has a
   `pages`-kind field, or its reverse lists stay empty until each source
   page is saved again.
4. **A published `config/tbtop-cms.php` needs two new keys.** Add
   `admin.pages.shared_blocks` (`Tbtop\Cms\Admin\Pages\SharedBlocksPage::class`)
   and `admin.pages.shared_block_edit`
   (`Tbtop\Cms\Admin\Pages\SharedBlockEditPage::class`) next to
   `layout_edit`. The service provider merges config with
   `mergeConfigFrom`, which is shallow: a published config replaces the
   whole `admin` array and never receives new nested keys. Without the two
   keys the shared-block routes do not exist and "Make shared" in the page
   editor fails with a 500. The new `blocks.discover`, `blocks.registry_path`
   and `blocks.components_dir` keys are optional: the code falls back to
   their defaults when they are missing.
5. **Regenerate the block files.** `php artisan cms:blocks:types` now also
   writes `registry.generated.ts` (next to the types file; catalog plus a
   component map) when the components folder (`blocks.components_dir`,
   default `./blocks`, relative to the registry file) exists. It then fails
   if a registered block that is placeable somewhere has no
   `<StudlyKind>.tsx` exporting `<StudlyKind>` there, or if two kinds map to
   one component name. `--check` verifies both files. A host that keeps the
   folder but its own catalog and registry sets `blocks.registry_path` to
   `false`; a host without the folder gets only the types file, as before.
   Block classes can be found by scanning folders with
   `blocks.discover` (`namespace => directory`, subfolders map to
   sub-namespaces) instead of listing each one in `blocks.types`.
6. **A leaf's type follows its category.** A page given a category becomes
   an article; an article whose category is removed becomes a page. Under
   other containers that allow `page` children (a host `section`, say) a
   page stays a page. The pages list has one tab per page type that has
   pages, keyed and filtered by `type` (`?tab=page`, `?tab=article`, a host
   type's key), between "All" and "Deleted". The old `?tab=categories`,
   `pages` and `articles` values and the `tbtop-cms::pages.tabs.categories`,
   `.pages` and `.articles` translation keys are gone: update bookmarked
   links and drop those keys from lang overrides. A
   type change that would orphan the page's stored subtype is rejected on
   `type`; it used to drop the subtype silently.
7. **`BlockContentResolver` has new constructor dependencies**
   (`PageTypeRegistry`, `BackReferences`). This only matters
   to a host that builds it with `new`; container resolution is unaffected.
8. **Content rows may carry `shared: <id>` with an empty `data`.** A seeder,
   export or any code that reads a page's or layout's `content` directly
   sees no data for such a row; resolve it with
   `app(Tbtop\Cms\SharedBlock\SharedBlocks::class)->dataOf($row, $kind)`.
9. **`type` is a base and `subtype` one of its subtypes, for every writer.**
   A `Page` save that changes either column now throws a `DomainException`
   when `type` is a subtype key or `subtype` is not a registered subtype of
   `type` — seeders and host code included, not only the admin form. Fix
   seeders that write `type = '<subtype>'` (store the base in `type`, the
   subtype in `subtype`). Run `php artisan cms:doctor` after migrating:
   `page_type_pairs` lists stored pages that break the rule (they still
   render, but any later type/subtype change is refused until fixed), and
   `page_subtype_bases` lists subtypes whose `base()` is not a registered
   top-level type.
10. **With `tbtop-cms.roles` on, review two gates.** Give
    `tbtop-cms.admins` to whoever besides the owner must manage other admins
    (only then can they edit or revoke them). Make sure the users of any
    host page with a media field hold `tbtop-cms.media`, `.pages`,
    `.settings` or `.design`, or the media API refuses them.

11. **Run `php artisan tbtop:media-regenerate` once** after updating
    tbtop/admin, so media uploaded earlier gets the `sm`/`md`/`lg` variants
    `mediaImage()` lists in its `srcset`.
12. **Page types that implement `PageTypeInterface` directly** add
    `listedInAll()` and `archiveOf()` (see their section above).
13. **Run `php artisan migrate`** for the collections:
    `2026_10_28_000000_create_entries_table`, then
    `2026_10_28_000001_move_contacts_to_collections` (no `down()`). A
    published `admin.pages` config adds `collection_entries` and
    `collection_entry_edit`; the host's admin JS imports
    `resources/js/cms/admin/blocks.ts`.
14. **Code that builds `SiteContacts` or `RobotsTxt` with `new`** passes the
    new dependency (`CollectionEntries`, `ContentSignals`) or resolves it from
    the container.
15. **Pages API integrations calling more than 60 times a minute per token
    user** raise `tbtop-cms.api.throttle` (or set it to `''` for no limit).
16. **A `Content-Signal` line in `seo.robots_extra`** moves to SEO settings →
    *For AI*: robots.txt now drops it from the extra lines.
17. **A host copy of `CmsPage.tsx`** renders `page.heading` when `page.id` is
    `null` (fallback error pages).
18. **Page types that implement `PageTypeInterface` directly** add
    `toMarkdown()` (see "Markdown versions of pages for AI agents").

The remaining behaviour changes (form-resolved block props, Problem blocks,
`page.fields` as an object, page-text fallback, site contacts, the admin
manager, the media API gate, failed retries, notification render failures,
breadcrumb filtering, per-locale preview links) have their own sections above.
