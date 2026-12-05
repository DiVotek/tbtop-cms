# SEO

> Part of the host-builder guide. Start at [./README.md](./README.md).

This file owns everything under `Tbtop\Cms\Frontend\Seo\*`: the `seo` page
prop and its resolver, structured data, the sitemap, robots.txt, GTM
injection, the SEO audit/checklist, and the 404 log. Redirect mechanics live
in pages.md; installing the package and wiring `@cms/admin/blocks` /
`tbtop-cms::head` into the host's root view is wiring.md's job — this file
assumes that wiring exists and describes what it produces.

## The `seo` prop and how it is resolved

`SeoResolver::resolve(Page $page, string $locale, array $breadcrumbs = [],
?SchemaContext $ctx = null, array $blockNodes = [])` is the single source of
truth for the `seo` prop shared with every CMS page response. `$breadcrumbs`
is `Breadcrumbs::ancestors()` (real ancestry, feeds `{parent}` only) — **not**
`Cms::breadcrumbs()`, whose trail starts at home and ends at the page itself. It returns one
flat array — title, description, canonical, image fields, OG/Twitter fields,
article fields, `alternates`, `xDefault`, `favicon`, verification tokens, and
`jsonLd`. Nothing else in the package re-derives these values for rendering;
`SeoChecklist` and `SeoAudit` re-derive only the *cheap* cascades (via
`PageOwnSeo`) to avoid paying for a full `resolve()` per page in a loop.

`$ctx` and `$blockNodes` exist for `Block::toSchema()` (below): a caller that
already built a `SchemaContext` (`PageController` does, to resolve block
schema against the same context this call publishes) passes it in so
`resolve()` doesn't rebuild an equivalent one; `$blockNodes` are ready
JSON-LD nodes appended into `jsonLd`. Both default to the pre-existing
behavior — every other caller (`ErrorResponse`, `SitemapEntryBuilder`) is
unaffected.

Field-by-field:

- **title** — `SeoTemplates::title($page->type, $locale)` picks a template:
  per-subtype, then per-type (`seo.type_templates.{type}.title`), else site-wide
  (`seo.title_template`). An empty template falls back to the legacy
  `{title} {seo.title_suffix}` behavior (`SeoTextRenderer::titleWithSuffix()`) —
  existing sites with no template configured render byte-identical titles.
  The `{title}` placeholder is the *own* title cascade: `seo.title` →
  `page.title` → `page.name` (`PageOwnSeo::title()`), all in the requested
  locale first; only then `page.title` → `page.name` in the default language
  (`seo.title` has no language fallback). `page.title` is deprecated: the
  editor no longer has a field for it, and migration
  `2026_10_26_000000_copy_page_title_to_seo_title` copies it into an empty
  `seo.title` per locale. It stays in the cascade so a stored value a host
  wrote outside the admin renders as before. Templates also support
  `{site_name}`, `{sep}` (`seo.title_separator`, default `—`), `{parent}`
  (nearest live ancestor, labelled `name` → `title`; empty when none), `{date}`
  (published date, only when the page `isLive()`).
  `SeoTextRenderer::cleanupRendered()` collapses whitespace and strips dangling
  separators left by an empty placeholder — one template can serve both a
  top-level and a nested page.
- **description** — same two-rung template lookup
  (`seo.description_template` / per-type), wrapping the base cascade
  `seo.description` → `page.summary` → `seo.default_description`
  (`SeoResolver::description()`).
- **ownTitle / ownDescription** — the cascades *without* the site-wide
  filler rung (no template, no `seo.default_description`). These exist so
  "is this page's own content filled in" can be answered without a template
  making every title non-empty; only `SeoChecklist`/`SeoAudit` read them.
- **canonical** — `validCanonicalOverride($seo, $locale)` if the page's
  `seo.canonical` for this locale parses to an absolute `http`/`https` URL
  with a host, else `PageUrl::build($page->pathFor($locale), $locale)`. The
  override is re-validated at read time, not trusted from storage, because
  rows can predate the validation rule or be written directly. `og:url` and
  the sitemap's per-locale `loc` reuse this same value/method.
- **og:locale / og:locale:alternate** — the language's `og_locale` column
  (`language_TERRITORY`, e.g. `en_US`; editable in Admin → Languages). New
  languages get it from `LocaleCatalog::defaultOgLocale()`, and the
  migration backfilled existing rows the same way. A language with no
  `og_locale` publishes no `og:locale` (`seo.ogLocale` is `null`) and is
  left out of the alternates — a bare `en` is invalid per ogp.me.
- **image (og:image, alt, mime, width, height)** — `ownImage` first: `seo.og_image`
  override, else `page.image` (`PageOwnSeo::namesImage()` /
  `ownImageDetails()`). If the page names *no* image at all, falls back to
  `seo.default_og_image`. A page that named a broken media id still gets
  nothing rather than silently substituting the site default — the editor's
  choice is honored even when it fails to resolve. `mime` is only kept when
  it starts with `image/` (the media library also stores PDFs etc.).
  `og:image:width`/`:height` come from the media row's `width`/`height`,
  published only as a pair.
- **noindex** — `! $page->is_indexable || ! IndexingSetting::enabled()`.
  Draft/expired/unpublished pages are excluded from the frontend entirely
  (routing, not `noindex`) — this flag only covers a *live* page an editor
  marked non-indexable, or a site-wide indexing kill switch.
- **hreflang alternates** — one absolute URL per frontend-active locale for
  which the page has a slug (`Page::pathFor()`), minus any locale
  canonicalized away (its `seo.canonical` override names a different URL —
  the sitemap's exclusion rule below). `SeoAlternates::forPage()` owns the
  list; the sitemap reads the same one (`SeoResolver::alternates()`), so head
  and sitemap always agree. `xDefault` points at the default locale's
  alternate, if present (`null` when that locale is canonicalized away), and
  `ogLocaleAlternates` is derived from the same filtered list.
- **robots (meta)** — driven by `noindex` only; there is no separate
  `robots` field beyond that boolean (rendered as `<meta name="robots"
  content="noindex">` when true, omitted otherwise). The same verdict also
  goes out as an `X-Robots-Tag: noindex` response header — see
  "Noindex header" below.
- **jsonLd** — see Structured data below.

## Where each value is edited

| Value | Source of truth | Override path |
|---|---|---|
| Page meta title/description | `page.seo` JSON column (`seo.title`, `seo.description`) | Page edit → SEO tab: *Meta title*, *Meta description* (`PageForm::seoFields()`) |
| Focus keyword | `page.seo.focus_keyword` | SEO tab: *Focus keyword* — drives `SeoChecklist`'s keyword-presence checks only, never rendered |
| OG title/description/image | `page.seo.og_title` / `og_description` / `og_image` | SEO tab → *Social* section (`og_image` is a plain scalar, not translatable — an image isn't per-locale) |
| Canonical override | `page.seo.canonical` (translatable) | SEO tab: *Canonical URL* (validated `url:http,https`) |
| Schema.org node type | `page.seo.schema.type` | SEO tab → *Schema* section, only present when the page type's `schemaTypes()` offers more than one key |
| Article author / publisher | `Settings` (`seo.identity.type` / `.name`) | SEO settings → *Identity* tab for the type; the name falls back to `site.name` (Site settings) unless a legacy `seo.identity.name` value exists — same entity (same `@id`) as the site-wide identity node |
| `is_indexable` | `page.is_indexable` column | Page edit sidebar → *Publication* card, not the SEO tab |
| Site title/description templates, separator | `Settings` (`seo.title_template`, `seo.description_template`, `seo.title_separator`) | Admin → SEO settings → *Titles* tab |
| Legacy title suffix | `Settings` (`seo.title_suffix`) | No field: still mapped by `SeoSettingsPage` and honoured by `SeoTextRenderer` when a value already exists in the database (legacy/scripted); `seo.title_template` replaces it in the UI |
| Per-page-type templates | `Settings` (`seo.type_templates.{type}.{title\|description}`) | SEO settings → *Type templates* tab, one pair per registered page type and subtype; a page reads its subtype's pair first, then its type's |
| Default description / default OG image | `Settings` (`seo.default_description`, `seo.default_og_image`) | SEO settings → *Titles* / *Social* tabs |
| Twitter card mode | `Settings` (`seo.twitter_card`) | SEO settings → *Social* tab (`auto` picks `summary_large_image` iff an image resolved) |
| Site identity (Person/Organization/OnlineStore/LocalBusiness) | `Settings` (`seo.identity.*`; telephone, email and profile links only from the built-in Phones/Emails/Socials collections) | SEO settings → *Identity* tab exposes type and, for the organisation types, legal name, address, plus the LocalBusiness subtype, opening hours and geo; name/logo fall back to the site's own `site.name`/`site.logo` unless a `seo.identity.name`/`seo.identity.logo` value already exists in the database (legacy/scripted values still win); telephone, email and sameAs are edited on the admin's Collections page only |
| Indexing master switch | `Settings` (`seo.indexing_enabled`) | SEO settings → *Indexing* tab — gates robots.txt, the sitemap route (404s when off), and every page's `noindex` |
| Sitemap chunk size | `Settings` (`seo.sitemap_per_chunk`), falls back to `config('tbtop-cms.seo.sitemap.per_chunk')` | SEO settings → *Indexing* tab; config is the fresh-install default only |
| Custom robots.txt lines | `Settings` (`seo.robots_extra`) | SEO settings → *Indexing* tab — lines claiming an owned directive (`user-agent`/`allow`/`disallow`/`sitemap`/`content-signal`) are rejected at save time |
| IndexNow submissions (on/off) | `Settings` (`seo.indexnow.enabled`; the key `seo.indexnow.key` is generated, never edited), endpoint in `config('tbtop-cms.seo.indexnow.endpoint')` | SEO settings → *Indexing* tab; see IndexNow below |
| llms.txt (on/off, summary, notes, page types, pages per type) | `Settings` (`seo.llms_txt.*`) | SEO settings → *For AI* tab; see llms.txt below |
| Markdown versions of pages (on/off) | `Settings` (`seo.markdown.enabled`) | SEO settings → *For AI* tab; see Markdown for agents below |
| Content signals for AI use | `Settings` (`seo.content_signals.*`) | SEO settings → *For AI* tab; see robots.txt below |
| GTM container id | `Settings` (`seo.gtm_container_id`) | SEO settings → *Integrations* tab (accepts bare id or the full install snippet) |
| Search-console verification tokens | `Settings` (`seo.verification.google` / `.bing`) | SEO settings → *Integrations* tab (accepts bare token or the pasted `<meta>` tag) |
| 404 log toggle / retention | `Settings` (`seo.not_found.enabled`, `seo.not_found.retention_days`) | SEO settings → *Not found* tab |
| Sitemap enabled at all, chunk-size fresh-install default, 404 noise patterns, 404 auto-prune schedule | `config/tbtop-cms.php` (`seo.sitemap.enabled`/`.per_chunk`, `not_found.ignore`, `not_found.auto_prune`) | Host config only — no admin UI |

An admin save rewrites only the SEO tab's own `page.seo` keys (and
`schema` when the form shows it); any other key a host stores there survives.

All `Settings`-backed values are read through a single reader class
(`IndexingSetting`, `SeoTemplates`, `GtmContainerId`, `VerificationToken`)
rather than ad hoc `Settings::get()` calls scattered around — reuse those
readers if a host needs the same value outside the resolver.

## Server-rendered head

`resources/views/head.blade.php` (included by the host's root Blade view,
see wiring.md) reads `$page['props']['seo']` off the raw Inertia payload and
renders every tag (title, meta description, canonical, robots, favicon,
verification meta tags, hreflang `<link>`s, OG/Twitter meta, article meta,
JSON-LD `<script>` tags) with a `data-inertia="<key>"` attribute. Client-side,
`resources/js/cms/CmsHead.tsx` (the exported `CmsHead` component that
`CmsPage.tsx` renders — a host-owned `CmsPage.tsx` renders it too, see
recipes.md) renders the identical set through Inertia's
`<Head>` with matching `head-key` props — Inertia's head manager recognizes
matching keys on hydration and updates in place instead of duplicating
(`<title>` is the one exception, matched by tag name). Both sides must stay
in lockstep on which keys they emit; changing one without the other
reintroduces duplicate tags on hydration.

`head.blade.php` renders **nothing** when SSR is enabled
(`tbtop-cms.ssr.enabled`) and the SSR gateway actually served this request —
in that case the gateway's own head output (produced by the same
`CmsHead.tsx` code) already covers everything, and `Inertia\Ssr\SsrState` is
consulted once per request (memoized) to make this check free. If SSR is
down, returns null, or is off, the Blade fallback renders exactly as if SSR
never existed — SSR failure never means "no head". It also renders nothing
when `$page['props']['seo']` is absent — the root view is reused by non-CMS
routes.

## Structured data (JSON-LD)

Two classes build everything the package emits automatically, assembled by
`SeoResolver::jsonLd()` into the `seo.jsonLd` list (rendered in that fixed
order — `head.blade.php` and `CmsHead.tsx` both key on array index, not
`@type`, so order must not change):

1. **`JsonLd::website()`** — a `WebSite` node (name + root URL), emitted
   whenever `site.name` is set.
2. **`JsonLd::breadcrumbList()`** — a `BreadcrumbList` from the same trail
   as the `breadcrumbs` prop (`Breadcrumbs::forPage()`: site root, ancestry,
   the page — a non-live ancestor or root left out), except that the page's
   own item carries the canonical URL rather than its slug path. A top-level page lists `Home › Page` and a
   nested one `Home › Category › Article`. Omitted on the home page itself,
   and on a site with no seeded root page (`is_system` + no parent —
   `PageSeeder`), where the trail is the plain ancestry and so needs two
   real levels.

   `{parent}` does not read this trail: it uses `Breadcrumbs::ancestors()`,
   so it stays empty on a top-level page.

   The root crumb is labelled from the home page's `name`/`title` with the
   usual locale → default-locale fallback; `PageSeeder` writes those only in
   the default locale, so until an editor translates the home page the crumb
   shows the default-locale label in every locale.
3. **The page's own node(s)** — built by a `Tbtop\Cms\Frontend\Seo\Schema\
   SchemaTypeInterface` resolved through `SchemaTypeRegistry`
   (`Frontend/Seo/Schema/`), one node per page (`build()` returns a
   `list<array<string,mixed>>`, but every built-in returns exactly one).
   Which key a page gets is a two-step lookup, not a hardcoded `match` on
   `page->type` any more:
   - `PageTypeInterface::schemaTypes(): non-empty-list<string>` lists the
     keys a page type may publish, first element the default. A page is
     judged by `PageTypeRegistry::schemaTypesFor()`: its subtype's list when
     the subtype is registered, else its base type's (a subtype is the more
     specific declaration; one extending its base's class inherits the
     base's list)
     (`BasePageType` → `['WebPage','AboutPage','ContactPage','ItemPage']`,
     `ArticleType` → `['Article','NewsArticle','BlogPosting']`,
     `CategoryType` → `['CollectionPage']`).
   - `SchemaSelector` (`Frontend/Seo/Schema/SchemaSelector.php`) reads
     `page.seo.schema.type` (the only key left under `seo.schema` — the
     rest of the old structured-data form fields are gone, see below): a
     page whose type isn't registered in `PageTypeRegistry` gets `WebPage`.
     The list is first narrowed to the keys `SchemaTypeRegistry` knows
     (`SchemaSelector::availableKeys()`, which also feeds the SEO tab's
     *Schema* select): a key no schema type registers — a typo, or a host
     schema class missing from `seo.schema_types` — is skipped rather than
     failing the render or the editor. A stored key outside the narrowed
     list (or none stored at all) falls back to its first element, and to
     `WebPage` when nothing is left. `cms:doctor` names every type and
     unknown key under `unknown_schema_types`.

   `SchemaContext` (`Frontend/Seo/Schema/SchemaContext.php`, built once per render by
   `SchemaContextFactory::make()` and reused by `openGraph()`, `build()` and
   every block's `toSchema()`) carries `page`, `locale`, `source` (the page type's
   `source()`, null for content-only types), the same
   `name`/`description`/`url`/`image` inputs the rendered head tags use
   (plus `imageAlt`/`imageMime`/`imageWidth`/`imageHeight` for the og:
   tags, so the media lookup runs once),
   and `author` (`array{'@type': string, name: string, '@id'?: string}|null`,
   derived from the site identity settings, null when the identity type is
   `none` or the name is empty — `SeoResolver` always supplies this
   argument), and `publisher` (`array{'@type': string, name, url,
   logo?, '@id'?}|null` — set only for an organisation identity type:
   `organization`, `online_store` or `local_business`).
   `SchemaContext::baseNode(string $type): array` is the
   standard node every built-in starts from — `@context`/`@type`/`name`/
   `url` always (`name` is the page's `heading`, else its `name`: never the
   meta title or the deprecated `title`), `description`/`image` if non-empty, `datePublished`/
   `dateModified` from `publishedAt()`/`modifiedAt()`. `publishedAt(): ?string`
   is gated on `published_at !== null && isLive()`; `modifiedAt(): ?string`
   is unconditional on `updated_at`.

   A host adds a schema type by extending `SchemaType`
   (`Frontend/Seo/Schema/SchemaType.php`), not by implementing
   `SchemaTypeInterface` directly — same convention as `Block`. Required:
   `key()`, `build(SchemaContext $ctx): list<array<string,mixed>>`.
   Overridable, with defaults that fit most types: `label()` (defaults to
   `Str::headline($this->key())`) and `openGraph(SchemaContext $ctx): OpenGraph`
   (defaults to `OpenGraph::website()`).

   `SchemaTypeInterface::openGraph(SchemaContext $ctx): OpenGraph` drives
   `SeoResolver::resolve()`'s `ogType`/`articlePublishedTime`/
   `articleModifiedTime`/`articleAuthor`. `OpenGraph`
   (`Frontend/Seo/Schema/OpenGraph.php`) is a value object with `type`,
   `publishedTime`, `modifiedTime`, `author` (`OpenGraph::website()` sets
   `type` to `'website'` and leaves the rest null) — `page->type === 'article'`
   is not the check, each schema class owns its own Open Graph mapping.

   Built-ins: `WebPage`/`AboutPage`/`ContactPage`/`ItemPage` (plain node, no
   OG article semantics, `openGraph()` returns `OpenGraph::website()`);
   `Article`/`NewsArticle`/`BlogPosting` (`openGraph()` returns type
   `article` with `publishedTime`/`modifiedTime`/`author` from the context,
   node adds `headline` (`name` cut at the last whole word within 110
   characters), `mainEntityOfPage`, and, when set, `author` and
   `publisher`);
   `CollectionPage` (`hasPart` listing up to 100 live, indexable children,
   one query spent only for categories, `openGraph()` inherits
   `SchemaType`'s `OpenGraph::website()` default). A host adds a class
   extending `SchemaType` via `config('tbtop-cms.seo.schema_types')` or
   `SchemaTypeRegistry::extend()` (package convention, same before-boot
   timing as `PageTypeRegistry`).

   **Article author**: not a per-page field any more. `SchemaContext::$author`
   and, through it, the Article node's `author` and
   `articleAuthor`/`article:author` all come from the site identity settings
   (`seo.identity.type` + `.name`): the author carries the identity node's
   actual `@type` (`Person`, `Organization`, `OnlineStore` or the chosen
   LocalBusiness subtype such as `AutoRepair`), its `name`, and its `@id`
   (`{home url}#identity`); `none` or an empty name → no author at all.
   `publisher` is the same entity inline (`@type`, `name`, `url`, `logo` when
   set, `@id`) for the three organisation types, and absent for a `person`
   identity. The type mapping lives in `SiteIdentity::schemaType()`
   (`Frontend/Seo/SiteIdentity.php`) and is shared with the standalone
   identity node (below), so consumers merge the author, the publisher and
   the identity node into one entity.

   Removed with no migration of stored data: `ProfilePage` and its
   `profile_*` fields, `schema.article_type`
   (Article/NewsArticle/BlogPosting is now chosen the same way as the
   WebPage family, via `schemaTypes()` + the `schema_type` select), and
   `schema.author`. A row's stale `seo.schema.*` keys from before this
   change are simply ignored.
4. **Block-derived nodes** (`Block::toSchema()`) — zero or more nodes a
   page's own blocks contribute, placed after the page type's node(s) and
   before identity.

   `Block::toSchema(array $props, SchemaContext $ctx): ?array` is a hook on
   the abstract `Block` (`src/Block/Block.php`), default `return null;` —
   most blocks have no structured-data opinion, and a null return is simply
   dropped rather than published as an empty node. `$props` is this block's
   already-resolved output, the same shape `resolve()` returns (absolute
   media URLs, rendered richtext HTML) — not the raw envelope `data`.
   `$ctx` is the same `SchemaContext` the page type's own node built from:
   use `$ctx->url` for `mainEntityOfPage`, `$ctx->publishedAt()` /
   `$ctx->modifiedAt()` for dates. Never read `request()` inside
   `toSchema()` — nothing here guarantees an HTTP context.

   `PageController` calls `toSchema()` once per resolved block (via
   `BlockRegistry::get($block->kind)`) after block content resolution and
   before `SeoResolver::resolve()`, collects the non-null results, and
   passes them as `resolve()`'s `$blockNodes`. **Nested blocks are not
   walked**: the package does not recurse into a container block's child
   content, so a container block that wants its children's nodes in the
   graph must collect them itself inside its own `toSchema()`.

   FAQPage example (`workbench/app/Blocks/FaqBlock.php`, registered via
   `config('tbtop-cms.blocks.types')`):

   ```php
   public function toSchema(array $props, SchemaContext $ctx): ?array
   {
       $mainEntity = [];
       foreach ($props['items'] as $item) {
           if (trim($item['question']) === '') {
               continue;
           }
           $mainEntity[] = [
               '@type' => 'Question',
               'name' => $item['question'],
               'acceptedAnswer' => ['@type' => 'Answer', 'text' => $item['answer']],
           ];
       }

       return $mainEntity === [] ? null : [
           '@context' => 'https://schema.org',
           '@type' => 'FAQPage',
           'mainEntityOfPage' => $ctx->url,
           'mainEntity' => $mainEntity,
       ];
   }
   ```

   A VideoObject block reads its own resolved fields for `contentUrl`/
   `thumbnailUrl` and falls `uploadDate` back to the context when the block
   has no upload date of its own:

   ```php
   public function toSchema(array $props, SchemaContext $ctx): ?array
   {
       if ($props['videoUrl'] === null) {
           return null;
       }

       return [
           '@context' => 'https://schema.org',
           '@type' => 'VideoObject',
           'name' => $props['title'],
           'contentUrl' => $props['videoUrl'],
           'thumbnailUrl' => $props['thumbnail'],
           'uploadDate' => $props['uploadDate'] ?? $ctx->publishedAt(),
       ];
   }
   ```
5. **Identity** (`JsonLd::identity()`) — one node for the whole site, on
   every page, with `@id` = `{home url}#identity` (`SiteIdentity::id()`), or
   nothing when `seo.identity.type` is `none`. Name and logo fall back to
   the site's own `site.name`/`site.logo` when no
   `seo.identity.name`/`seo.identity.logo` is set. `telephone`, `email`
   and `sameAs` come only from the built-in Phones, Emails and Socials
   collections (see `SiteContacts`, collections.md): the first published
   phone, the first published email and every social `href`. There are no
   `seo.identity.telephone/email/same_as` keys any more — the
   `2026_10_07_000001` migration moved them into the contacts, and
   `2026_10_28_000001` moved those into the collections.

   | `seo.identity.type` | `@type` | Extra properties |
   |---|---|---|
   | `person` | `Person` | none (no `logo`) |
   | `organization` | `Organization` | `logo`, `legalName`, `telephone`, `email`, `address` |
   | `online_store` | `OnlineStore` | same as `organization` |
   | `local_business` | `seo.identity.subtype` (curated list in `SiteIdentity::SUBTYPES`, or `seo.identity.subtype_custom` when the subtype is `other`) | as `organization`, plus `geo` and `openingHoursSpecification` |

   Empty values are omitted, never emitted as `""`/`null`. `address` is a
   `PostalAddress` emitted only when street or locality is set; its
   `streetAddress`/`addressLocality`/`addressRegion` are translatable and
   fall back to the default locale's value (`LocalizedSeo::valueWithFallback()`),
   `postalCode` and `addressCountry` (ISO 3166-1 alpha-2) are not. Each
   opening-hours row becomes an `OpeningHoursSpecification` with schema.org
   day URLs (`https://schema.org/Monday`), all-day is `00:00`–`23:59`, a
   closed day has no row. `geo` is `GeoCoordinates`, emitted only when both
   latitude and longitude are set. Every stored value is re-validated at
   emit time (scripts can write settings): an unknown subtype falls back to
   `LocalBusiness`, a row with no valid day or a non-`HH:MM` time is
   dropped, non-numeric coordinates drop `geo`. In the SEO settings form,
   fields of a section hidden for the chosen type are neither validated nor
   saved (`exclude_unless` on the type), so a stale value behind a hidden
   section never blocks a save and its stored value is kept.

   `JsonLd::identity()` keeps its original five positional parameters; the
   optional trailing `$schemaType`, `$id` and `$properties` carry the
   subtype, the `@id` and the extra properties above. Without `$schemaType`
   the `@type` comes from `SiteIdentity::schemaTypeFor($type)`.

**What the host cannot add**: there is no hook or filter to append nodes to
this list beyond registering a new `SchemaTypeInterface` key, and
`SeoResolver`'s return shape and `SitemapController`/`RobotsController` are
not extendable from outside. Blocks the page renders (FAQ accordions,
service details, article body content, etc.) contribute **nothing** to
`seo.jsonLd` — the resolver never inspects block content, and there is no
`Block::toSchema()` yet (block-level schema is a later addition, not
available today — see recipes.md for the current workaround).

**Host pattern for block-derived schema** (what both real hosts that needed
it actually built; not shipped by the
package): a host-owned middleware shares a *separate* `schema` Inertia prop
built from the same block-resolution the page controller already does, and
the host's own `CmsPage.tsx` renders it as a second `<script
type="application/ld+json">` tag alongside the package's `seo.jsonLd`
output. Shape, from one of them:

- `app/Http/Middleware/AttachSchemaGraph.php` — registered on the frontend
  route group, resolves the current page via `PageResolver` + resolves its
  blocks via `BlockContentResolver`, calls `SeoResolver::resolve()` for the
  base title/description/canonical/image, and does
  `Inertia::share('schema', fn () => $this->builder->build(...))`.
- `app/Cms/Seo/SchemaGraphBuilder.php` — assembles a `@graph` array: one
  site-wide `Organization` node plus, per block, whatever
  `app/Cms/Seo/BlockSchema.php` maps that block `kind` onto (`Faq` →
  `FAQPage`/`Question`, `ArticleDetail` → `Article`, `ServiceDetail` →
  `Service`/`Offer`, anything else → `null`, dropped).
- The host's `CmsPage.tsx` renders it as its own `<script>` tag, **not**
  merged into `seo.jsonLd` — two independent structured-data script tags on
  the page is valid and simpler than trying to splice into the package's
  array.
- **Escaping**: when hand-building this script tag, escape `<` in the
  serialized JSON (`JSON.stringify(graph).replace(/</g, '\\u003c')` /
  PHP `json_encode(..., JSON_HEX_TAG)`) so a block's text content
  containing `</script>` cannot break out of the tag — the package does this
  in both `head.blade.php` (`JSON_HEX_TAG`) and `CmsHead.tsx`
  (`.replace(/</g, "\\u003c")`); a host-built script tag must do the same.

## Sitemap

Routes (`Cms::seoRoutes()`, called from `frontendRoutes()`): `sitemap.xml`
always serves a **sitemap index** (never a bare urlset, even on a small
site — the shape a crawler sees never has to change as the site grows),
pointing at `sitemap-{chunk}.xml` chunks (declared before the catch-all page
route so a page whose slug collides cannot shadow a chunk). Both routes
`abort(404)` when `IndexingSetting::enabled()` is false, checked outside the
cache so a still-warm cache entry never serves a 404 site's sitemap.
`tbtop-cms.seo.sitemap.enabled` (config only) can drop the routes entirely.

**Chunking** (`SitemapEntryBuilder`): rows-per-chunk = URL budget ÷ locale
count, floor 1 page per chunk (never split one page's locales across
files, never paginate forever). The budget is `seo.sitemap_per_chunk`
(Settings) if set, else `config('tbtop-cms.seo.sitemap.per_chunk')`
(default 1000), clamped to the protocol's 50,000 ceiling either way.

**Included**: live, indexable pages
(`Page::query()->live()->where('is_indexable', true)->whereNull('error_class')`),
one URL entry per locale the page has a slug for. The `error_class` filter is
belt and braces — an error page is already seeded `is_indexable = false` and
the admin form force-keeps it that way (see `docs/host/ai/pages.md`'s "Error
pages" section) — but it means an editor can never re-enable indexing for one
by flipping that flag. Each entry carries
`lastmod` (page `updated_at`), a depth-derived `priority` (home = 1.0, else
`max(0.3, 0.8 - depth*0.2)` — Google ignores `<priority>` since 2015, so this
needs no editor input), the page's *own* image only (never the site default
— listing the default against every URL would misclaim it), and
`xhtml:link` hreflang alternates for every other locale plus `x-default`.

**Excluded**: draft/expired/unpublished pages, non-indexable pages, and —
per locale — any locale whose `seo.canonical` override resolves to a
different URL than that locale's own sitemap address
(`SeoResolver::validCanonicalOverride()`, same check `canonical` uses). A
canonical that merely restates the same URL (trailing-slash/case cosmetic
differences only) does **not** exclude the locale. The rule lives in
`SeoAlternates`; the page head's `alternates`/`xDefault`/`ogLocaleAlternates`
leave out the same locales.

## robots.txt

`RobotsController` → `RobotsTxt::render()`. Two halves: an owned
`User-agent: *` group (`Allow: /` or `Disallow: /`, following
`IndexingSetting`, plus the owned `Disallow:` paths below when indexing is
on), then the editor's `seo.robots_extra` lines spliced
**inside** that same group (blank lines between them are stripped — a blank
line would end the group and orphan everything after it in a real
robots.txt parse), then a trailing `Sitemap:` line (only when indexing is on
*and* the sitemap route is enabled). Lines claiming an owned directive
(`user-agent`/`allow`/`disallow`/`sitemap`/`content-signal`, case-insensitive) are rejected
at save time in `SeoSettingsPage::guardRobotsExtra()`, not silently
stripped — an editor who wrote a conflicting line gets a validation error
naming it.

### Content signals

With `seo.content_signals.enabled` on, the owned group carries one
`Content-Signal:` line after the owned `Disallow:` paths
(contentsignals.org), e.g. `Content-Signal: search=yes, ai-input=yes,
ai-train=no`. Each signal reads its own key (`seo.content_signals.search`,
`.ai_input`, `.ai_train`); an unset one takes that default. Off by default,
and absent while indexing is off. Reader: `ContentSignals`.

### Disallowed paths

The owned group carries a `Disallow:` line per path in `RobotsRegistry`, in
this order: the admin prefix (`tbtop-cms.admin.prefix`, read per render so a
renamed panel stays covered) and `/login` (the redirect the package registers
when the host has no login route of its own), then
`tbtop-cms.seo.robots.disallow`, then every `RobotsRegistry::extend()`
closure. Paths are normalised to a single rooted form (`cart/` and `/cart`
collapse to one `Disallow: /cart`).

These lines appear only under `Allow: /` — below a site-wide `Disallow: /`
they add nothing. `Disallow` stays an owned directive, so a path cannot be
added through `seo.robots_extra`; a package adds its own from
`boot()`/`packageBooted()`:

```php
RobotsRegistry::extend(fn (): array => ['/_storefront']);
```

Unlike `BlockRegistry`, this registry is **not** boot-latched — it is re-read
on every render, so a late `extend()` still lands in the file.

### Noindex header

`PageController` sets `X-Robots-Tag: noindex` on a page response whose
resolved `seo.noindex` is true — the same value the meta tag uses, taken from
the props rather than recomputed. It therefore also covers the not-live case
(draft, scheduled, expired) that `SeoResolver` alone does not know about:
those are visible only through preview access, and the header keeps a leaked
preview URL out of an index.

**Install trap**: a static `public/robots.txt` shadows this route — see
wiring.md, "`public/robots.txt` must not exist".

## IndexNow

With `seo.indexnow.enabled` on (SEO settings → *Indexing*, off by default)
and indexing on, a page write is submitted to IndexNow
(`config('tbtop-cms.seo.indexnow.endpoint')`, default
`https://api.indexnow.org/indexnow`, which shares it with Bing, Yandex and
the other participating engines; Google does not take part). No host code.

**Key.** `seo.indexnow.key`, 32 lowercase hex, generated by
`IndexNowSettings::key()` when the switch is saved on (or on the first
submission) and kept. `GET /{key}.txt` (`tbtop-cms.indexnow-key`,
`IndexNowKeyController`) answers it as `text/plain; charset=UTF-8`; any
other key, IndexNow off or indexing off is a 404. The route is constrained
to the key's shape and declared before the page route, so every other
`*.txt` path behaves as before; a page path never ends in `.txt`. Once on,
the settings page shows the key file's URL.

**What is submitted** (`IndexNowListener`, on `PageSaved`,
`PageUnpublished`, `PageDeleted`): every locale URL of the page, from
`SeoAlternates::forPage()` (the hreflang list: a locale canonicalized away
is left out), when the page

- is live and indexable after the write (published, changed, created
  published), or
- just stopped being so: unpublished, deleted, switched to noindex, or its
  schedule changed while published.

A draft that stays a draft, a noindex page and an error page are never
submitted. A slug change submits the new URL only; the old one answers with
its redirect.

**When.** `IndexNowSubmitter` collects the URLs of the whole request and
POSTs once per host, `{host, key, keyLocation, urlList}`, after the response
is sent (`defer()`; at the end of the command for a console write such as a
seeder). No queue. A 5-second timeout; a failure or a non-2xx answer is
logged as a warning and never reaches the editor's save. Console writes use
`app.url` for the host, so seeding with IndexNow on submits the seeded pages.

## llms.txt

`GET /llms.txt` (`LlmsTxtController` → `LlmsTxt::render()`), in the default
locale, `text/plain; charset=utf-8`, following llmstxt.org. It is for agents,
not search results, so it sends `X-Robots-Tag: noindex`. Every other
frontend-active locale has its own at `/{locale}/llms.txt` (`/uk/llms.txt`):
the page route hands that path to `LlmsTxtController::forLocale()` once
`SetLanguage` has picked the locale, so `/en/llms.txt` for the default locale
301s to `/llms.txt` and a locale that is not on the frontend 404s. 404 until an
editor turns on `seo.llms_txt.enabled` (SEO settings → *For AI*), and while
indexing is off; `config('tbtop-cms.seo.llms_txt.enabled') === false`
removes the route. Cached with `CmsCache::rememberLive` per origin and
locale, so any content or settings write refreshes it (a changed
`seo.llms_txt.sections` config shows once the cache TTL runs out or the
cache is cleared).

The file, in order:

1. `# {site.name}` (the app URL's host when unset).
2. `> {summary}`: `seo.llms_txt.summary`, else `seo.default_description`.
3. The editor's notes (`seo.llms_txt.intro`), headings stripped: H1 and H2
   belong to the format.
4. Contacts: phones and emails (built-in collections), address and opening
   hours (identity settings), social links. The same sources as the
   identity JSON-LD node.
5. One `## {type}` list per base page type (`seo.llms_txt.types`, empty =
   all): live, indexable, non-error pages, up to `seo.llms_txt.per_type`
   (default 50, max 500). `- [label](url): description`: the label is the
   page's H1 (`heading`), else its `name`, never the meta title, which often
   ends in the site name; the description is the page's own SEO description,
   without the site templates; the URL is the
   page's `.md` while markdown versions are on. Articles newest
   first by `published_at`; every other type home first, then by depth,
   then `sort_order`, picked from that type's first 1000 pages by
   `sort_order`. Built-in types use the plural names in
   `tbtop-cms::llms.sections.*`, other types their `label()`.
   Articles are split by parent: one `## {category name}` list per page of
   base type `category` (any subtype) that has listed articles, named in the
   locale (else the default one) and in the order of the categories list,
   each up to `per_type`; then the generic article list for those whose
   parent is not a category. The category only names the list: its
   articles show even while it is unpublished or noindex.
6. Host sections from `config('tbtop-cms.seo.llms_txt.sections')`:

```php
final class DocsSection implements LlmsTxtSection
{
    public function title(string $locale): string
    {
        return 'Docs';
    }

    public function links(string $locale): array
    {
        return [new LlmsTxtLink('API', 'https://docs.example.com/api', 'REST reference')];
    }
}
```

7. `## Optional`: the sitemap (when the sitemap route is on) and this file in
   every other frontend language, `- [{language name}]({locale llms.txt})`;
   left out when both are empty.

**Install trap**: a static `public/llms.txt` shadows the route; the
`llms_txt` health check warns about it.

## Markdown for agents

The page route answers in markdown (`PageController` → `PageMarkdown`) when
the path ends in `.md` (`/about.md`, `/uk/about.md`; `/index.md` is the home
page) or the `Accept` header ranks `text/markdown` above `text/html`
(`MarkdownRequest::accepts()`: a tie goes to the type listed first, `*/*`
counts for HTML only, an Inertia visit is never markdown). Off until an
editor turns on `seo.markdown.enabled` (SEO settings → *For AI*), and while
indexing is off; `config('tbtop-cms.seo.markdown.enabled') === false` turns
it off for good. Without it, `/about.md` is an ordinary unknown path.

Only live pages: a draft or scheduled page 404s, even for an admin, and
redirects and 404s work as for the HTML path without `.md`. Not cached: it
costs one page render, like the HTML answer.

Headers: `Content-Type: text/markdown; charset=utf-8`, `Vary: Accept`,
`Link: <canonical>; rel="canonical"`, `X-Robots-Tag: noindex` on the `.md`
URL (Google takes the canonical only as a hint and would index the twin
beside the page) and, for an `Accept` request on the page's own URL, only
for a noindex page, so a cache that ignores `Vary` cannot noindex the HTML
page; `Content-Signal: …` while content signals are on. While markdown is on,
the HTML answer carries `Vary: Accept` and `Link: </about.md>;
rel="alternate"; type="text/markdown"`; while llms.txt is on it carries
`Link: </llms.txt>; rel="describedby"; type="text/plain"` for its locale's
file (`/uk/llms.txt` on a `/uk/…` page), with or without markdown. Neither
for a preview.

The document, in order:

1. YAML frontmatter: `title`, `description` (the rendered head values),
   `url` (canonical), `lang`, `image` (og:image), `alternates` (hreflang
   locale → URL, the current locale left out).
2. `# {heading}` (the page's title cascade when empty), the summary, the body
   (richtext → markdown, `RichtextMarkdownRenderer`: headings start at H2,
   links keep only the URLs the HTML renderer allows).
3. Every active block in order, by `Block::toMarkdown()` (blocks.md).
4. `PageTypeInterface::toMarkdown()`: by default, for a type that allows
   children, `## In this section` with the live, indexable children (label and
   own description as in llms.txt, `.md` links), up to `seo.llms_txt.per_type`.
5. `## About {site}`: the notes for AI (`seo.llms_txt.intro`) and the same
   contact lines as llms.txt; left out when both are empty.
6. The page's whole JSON-LD graph, the nodes the HTML head carries, as one
   `json` code block.

A type adds its own text by overriding `toMarkdown()`; call the parent to
keep the children list:

```php
final class ProductType extends BasePageType
{
    public function toMarkdown(Page $page, MarkdownContext $ctx): ?string
    {
        $product = $ctx->source;

        return $ctx->heading('Price') . "\n\n" . $ctx->text($product->price . ' UAH');
    }
}
```

`MarkdownContext` (`src/Frontend/Markdown/MarkdownContext.php`) carries
`page`, `locale`, `defaultLocale`, `url` (canonical), `source`, `fields`
(resolved type fields; `field($name)`), and helpers that escape stored text:
`text()`, `escape()`, `heading($text, $level = 2)`, `link()`, `list()`,
`richtext()`, `pageItem(Page)` (`[title](url.md): description`) and
`children($limit)`.

## Verification tokens and GTM

`VerificationToken::google()`/`::bing()` and `GtmContainerId` both accept
either a bare token/id or the full pasted snippet (search console `<meta>`
tag, or Google's two-part GTM install snippet) — `extract()` mines the
value out regardless of what was pasted, `valid()` gates what actually
reaches rendered markup. Both extract-and-validate again at *read* time
(`fromSettings()`), not only on save, so a value written by a script or
directly to the database is still safe to render.

**Where GTM is injected**: `InjectGtm` middleware (registered in
`Cms::frontendRoutes()`, frontend routes only — admin never passes through
it), rewriting the response body *after* render: the loader `<script>`
right after `<head>`, the `<noscript>` iframe right after `<body>`. This is
deliberate — a fresh install gets GTM with zero root-view wiring beyond the
existing `tbtop-cms::head` include, and because injection is post-render it
survives regardless of SSR/CSR. It only touches full-page HTML GET
responses (`text/html`, non-Inertia-XHR, non-JSON, non-redirect) — the
sitemap XML, robots.txt, and the form-submit JSON endpoint share this same
route group and are never rewritten.

## SEO audit and per-page checklist

**`SeoChecklist::for(Page $page, string $locale)`** — rendered beside the
page editor's SEO tab (`PageForm::seoFields()` → `PageSeoFields::seoChecklistSection()`,
client component `resources/js/cms/admin/seoChecklist.tsx`, needs
`@cms/admin/blocks` imported — see wiring.md). Checks, each `pass`/`warn`/
`fail`, `required` ones affecting result-list appearance
(`title`, `description`, `indexable`, `canonical`, `duplicate_title`,
`duplicate_description`):

- **title / description** — presence only (`ownTitle`/`ownDescription`,
  pre-template), `fail` when empty. Length is not checked here — the
  SERP preview meter measures pixel width live as the editor types.
- **og_image** — `warn` when nothing resolved (own image or site default).
- **indexable** — `warn` (not `fail`) when a *published* page has
  `is_indexable = false` — a legitimate configuration (thank-you page,
  intentional duplicate), just worth surfacing.
- **canonical** — `warn` when the canonical's host differs from the site's
  own host (case-insensitive compare).
- **hreflang** — `warn` only when the page has a slug in *some but not all*
  frontend-active locales; fully absent from a locale is normal.
- **focus_keyword checks** (4, only when `seo.focus_keyword` is set for the
  locale) — presence of the keyword in the **rendered** title, rendered
  description, `heading`, and slug. `focus_keyword` itself warns when empty.
- **duplicate_title / duplicate_description** — compares this page's rendered
  title/description against every other non-error page's rendered
  title/description (drafts included; via `renderedTitle()`/`renderedDescription()`, breadcrumbs resolved
  lazily only if the template uses `{parent}`) — `warn` on a collision,
  including collisions a template that omits `{title}`/`{description}` can
  create even between pages with distinct own values. Empty short-circuits
  to `pass` (nothing to collide with). Both checks share a single cursor
  pass over the other pages rather than scanning twice.

**`SeoAudit::run()`** — the site-wide report (`SeoReportPage`, admin nav
group "content", gated behind the `tbtop-cms.redirects` ability). One query for every *live* page except the error pages
(`Page::query()->live()->whereNull('error_class')` — a scheduled or expired
page is excluded, and so are the error pages, as in the sitemap; the
pages-scanned count uses the same filter), then plain PHP, deliberately never calling
`SeoResolver::resolve()` per page (would build alternates/JSON-LD/every OG
field × pages × locales). Issues: `missing_title`/`missing_description`
(fail), `missing_translation` (warn — no own `title`/`name` in a locale,
fallback disabled), `duplicate_title`/`duplicate_description` (warn,
locale-scoped, built in one pass per locale over the already-loaded pages),
`missing_og_image` (warn), `noindex` (warn, locale-independent).

`SeoReportPage` renders as two tabs. **Overview**: a summary alert, four KPI
stat cards (pages scanned, pages with issues, failures, warnings — each with
a sparkline once at least two days of snapshot history exist), a donut chart
of issues by severity, a bar chart of issues by type, and a line chart of the
last 90 days of snapshot history (fail/warn/pages-with-issues). **Details**:
one collapsible per page with issues (fail-containing pages first, then by
issue count), each holding a list of that page's issues.

**Daily snapshots** (`tbtop_seo_audit_snapshots`, one row per calendar day,
`Tbtop\Cms\Seo\Models\SeoAuditSnapshot`) back the Overview sparklines and
history chart. `issue_counts` is keyed by the stable issue key
(`missing_title`, `duplicate_description`, …), never the translated label, so
rows written in different locales stay comparable. `php artisan cms:seo:snapshot` runs the audit and
upserts/updates today's row via `SeoAuditSnapshotWriter` — it is **not**
auto-scheduled by the package, so a host wanting daily history needs its own
cron entry for it. As a fallback so history still accumulates without cron,
`SeoReportPage::view()` also writes/updates today's snapshot on every page
load — coarser (at most as often as the report is opened), but sufficient to
build a trend over time on a low-traffic admin.

## 404 log

`src/NotFound/*`. `PageNotFound` event → `RecordsNotFoundHit` listener,
deferred to `app()->terminating()` (a dead-URL visitor must never wait on a
write) and written via an atomic upsert keyed on `(locale, path_hash)` —
not select-then-create, which races under bot traffic. Recorded per hit:
path, locale, running `hits` count, last referer/user-agent (truncated),
first/last seen timestamps.

**Noise filter**: `NotFoundNoise::shouldIgnore()` drops a path before it is
ever counted — case-insensitive substring match against
`config('tbtop-cms.not_found.ignore')` (default: `.php`, `.env`, `wp-`,
`.git`, `.well-known`, `xmlrpc`, `.aspx`, `.cgi`), plus anything over 2048
chars. Config-only, no admin UI — it is a deployment-level scanner filter,
not a per-site editorial choice.

**Toggle and retention** live in Settings, not config:
`seo.not_found.enabled` (recording on/off, SEO settings → *Not found* tab —
an unset/null value reads as **enabled**, same "absent means on" rule
`IndexingSetting` uses) and `seo.not_found.retention_days` (default 90 when
unset or `< 1`, to avoid a blank field wiping the whole log on a scheduled
run). `cms:not-found:prune` deletes rows with `last_seen_at` older than the
retention window; scheduled daily by the package itself unless
`tbtop-cms.not_found.auto_prune` (config) is `false`.

The log keeps recording exactly as above even though a 404 now renders a
real page (see "Editable error pages" below) — `PageController::notFound()`
still dispatches `PageNotFound` before it throws, and the redirect lookup
still runs first and still wins over both the log and the error page.

## Editable error pages

`src/Frontend/Errors/*`. `Cms::errorResponse(Request $request, int $status):
Response` always returns a response, in three fallback layers:

1. The seeded DB page for that status's `ErrorClass` (`4xx`/`5xx` —
   `ErrorPageResolver`), rendered through the normal `Cms/Page` Inertia
   component — same pipeline as any other page, so it picks up the host's
   `SiteChrome` for free (there is no package Blade layout — see
   `docs/host/ai/wiring.md`). `seo.noindex` is forced `true` and
   `canonical`/`ogUrl` are forced `null`: an error page carries no slug (see
   `docs/host/ai/pages.md`), so `SeoResolver`'s own canonical would be a
   made-up `/`-rooted URL. `seo.jsonLd` and `breadcrumbs` are forced `[]`:
   a `BreadcrumbList`/`WebPage` would claim "Home › 404" lives at the home
   URL.
2. Missing/unpublished page (e.g. seeder not run yet): the same `Cms/Page`
   component with an empty `render` spec (a root with no children) and `page.heading` from
   `tbtop-cms::errors.{4xx,5xx}.heading` — never Laravel's stock error view.
3. **5xx only**: if rendering the page itself throws, a static Blade view
   (`resources/views/errors/fallback.blade.php`) with no DB/Inertia/Settings
   dependency, so a broken database or a broken block cannot take down the
   error page meant to report it.

**Auto-registration** (`ErrorPagesWiring::wireErrorPages()`), gated by
`config('tbtop-cms.errors.handle')` (default `true`): registers a
`renderable()` on the host's exception handler for
`Symfony\Component\HttpKernel\Exception\HttpExceptionInterface`, whitelisted
by `config('tbtop-cms.errors.statuses')` (default `[404, 500, 503]`) — any
other status falls through to stock Laravel untouched. Also falls through
(returns `null`) when: the status is 5xx and `app.debug` is `true` (Ignition
needs the real exception), or the request path is under the admin prefix
(`config('tbtop-cms.admin.prefix')`), or the request expects JSON (an API
client keeps Laravel's stock JSON body). `PageController`'s own 404 catch-all
throws `NotFoundHttpException` like any other route, so it goes through this
same registration and obeys every gate above — `errors.handle = false` leaves
the CMS's own not-found handling to stock Laravel too.

**Maintenance mode**: a plain `php artisan down` is enforced by Laravel's
`PreventRequestsDuringMaintenance` middleware, which throws a `503`
`HttpException` through the exception handler — so, with `503` in
`tbtop-cms.errors.statuses` (the default) and `app.debug` off, frontend
requests get the seeded 5xx error page above. Only `--render=<view>`
(answered from `public/index.php` before the framework boots) and
`--redirect` (a redirect, not an exception) bypass this package. To keep Laravel's own maintenance
screen without `--render`, drop `503` from `tbtop-cms.errors.statuses`.

## Redirects, briefly

Redirects affect indexability (status code, external targets) but are
otherwise pages.md's topic. `Redirect.status_code` is a plain integer column
(auto-redirects written by `RedirectWriter` on a slug change default to
`301`); external targets are rejected unless their host is listed in
`tbtop-cms.redirects.allowed_external_hosts` (config, exact case-insensitive
match, no subdomain wildcarding).
