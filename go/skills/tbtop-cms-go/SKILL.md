---
name: tbtop-cms-go
description: Builds sites on tbtop cms for Go (github.com/DiVotek/tbtop-cms/go/cms) from the installed module's doc comments. Use when adding or changing blocks, Resolve, field types, page types, layouts, settings groups, collections, system pages, form blocks, notifications or the cms wiring in bootstrap, and before building a feature the cms may already have (SEO, social images, redirects, backups, consent, webhooks).
---

# tbtop cms for Go

The cms sits on the tbtop admin (`github.com/DiVotek/tbtop/packages/go/admin`): its editor screens are admin pages, so admin questions (fields, forms, `S`) go to the `tbtop-admin-go` skill when the app has it, else `go doc` of the admin.

## 1. Read the installed version first

The doc comments of the version this app depends on are the reference; the PHP package differs.

```sh
go doc github.com/DiVotek/tbtop-cms/go/cms                  # overview: blocks, resolving, types, layouts, settings…
go doc github.com/DiVotek/tbtop-cms/go/cms Config           # everything a host declares
go doc github.com/DiVotek/tbtop-cms/go/cms ResolveContext   # what a Resolve can read
```

The module directory holds `README.md` (the long-form host guide), `cms/example_test.go` (a runnable host setup) and the stock blocks in `cms/blocks`:

```sh
.agents/skills/tbtop-cms-go/scripts/source-path.sh
```

Done when the API you are about to call is in `go doc` output for the installed version.

## 2. Concepts

- **Config** — explicit registration: every block, page type, layout, field type, settings group, collection and system page is listed. A bad declaration fails the start.
- **Block** — `Kind()` + `Form(s)`. Props are the form's values unless a typed `Resolve(rc, in Fields) (Props, error)` exists (found by reflection at start).
- **Kind** — stored in every page: renaming it orphans those blocks.
- **ResolveContext** — the page, locale, settings, host strings, request query and page lookups during a resolve.
- **Source** — `cms.NewSource` + `rc.Load`/`rc.LoadMany`: one query per source per wave, however many blocks ask.
- **FieldType** — a stored value with its own admin field and resolve; `cms.Field[T](s, name)` builds it typed.
- **PageType / Layout / SystemPage** — kinds of page, what wraps a page ("shell" wraps all), pages that must always exist.
- **Form block** — embeds `cms.Accepts[Request]`; the submit is validated into the laravel-go request, then `Handle` or the inbox.

## 3. What the cms already has

Look here before building something for the site, and after an upgrade. Not in the list: the stock block kinds (`go/cms/blocks`), the API operations and the methods of single types, so search `go doc` for those too. Open an area's file for what each feature is for, whether it is off by default, and the settings, `Config` fields, commands and functions it is made of.

<!-- features:start (written by TestFeatures, see internal/features) -->

Every day:

- **Blocks and fields** (`features/blocks.md`): Blocks; Generated site types; Batched reads; Custom field types; Shared blocks; Layouts; Collections; Media library.
- **Pages and page types** (`features/pages.md`): Pages; Page types; Page pickers; Archive pages; Source-backed pages; System pages; Breadcrumbs through another page; Revisions; Draft preview links.

Set up once, often off until someone turns it on:

- **SEO** (`features/seo.md`): Indexing switch and robots.txt; Sitemap; IndexNow; Title and description templates; Descriptions written by the type; Social sharing card; Generated social images; Structured data; Identity; Redirects; 404 log; SEO report; SEO settings page.
- **AI readers of the site** (`features/ai.md`): llms.txt; Pages as markdown; Content signals.
- **Forms** (`features/forms.md`): Form blocks; Forms a template draws; Spam honeypot; Upload limits; Keep no submissions; Retry a failed delivery.
- **Notifications** (`features/notifications.md`): Mail, Telegram and the bell; The host's own notification types; The host's own channels; Replacing a built-in notification.
- **Analytics** (`features/analytics.md`): Site analytics; Consent banner; Traffic sources.
- **Admin access and audit** (`features/access.md`): Admin users; Access decided by the host; Section abilities; Sign-in and profile; Audit log.
- **API, MCP and webhooks** (`features/api.md`): Pages API; MCP for the owner's agent; The host's own operations; Webhooks.
- **Running the site** (`features/operations.md`): Backups; Site health; Content cache; Security headers; Debug.
- **Site setup** (`features/setup.md`): Installing; Languages; Name, logo and favicon; The host's own settings; Translating texts; URL helpers; Admin dashboard and client.

<!-- features:end -->

## 4. Practices

- Deciding whether content is a page field, a type field, a block or a layout part: read the `tbtop-cms-content` skill first.
- Start page types and schema types from `cms.DefaultPageTypes()` and `cms.DefaultSchemaTypes()`: the cms registers none itself.
- Facts only the JSON-LD needs per page (a SoftwareApplication's version, an event's dates) go in the schema type with `cms.SchemaTypeFields` (stored in `seo.<SeoKey>`, edited in the SEO tab and through `schema.fields` in the API), not in a page type field.
- `Resolve` runs concurrently with the page's other blocks: guard shared state. Call `rc.Load` on the goroutine the cms runs `Resolve` on; for several keys use `rc.LoadMany` instead of starting goroutines.
- Return `[]T{}` from a resolve, never a nil slice: nil is `null` on the wire and fails the generated schema. `nil` props leave the block out silently.
- Mail goes through laravel-go's mailer (`MAIL_MAILER`); the cms adds `smtp` (`MAIL_HOST`, `MAIL_PORT`, `MAIL_USERNAME`, `MAIL_PASSWORD`, `MAIL_SCHEME`) because laravel-go has none yet.
- Backups: `Config.Backup` (spatie/laravel-backup-go: database + local media, daily, failures to the staff), `cms:restore --force` to load one back; PostgreSQL/MySQL need their dump and client binaries on the server.
- Analytics (GA4, Meta, GTM, consent, `site.Track`, `Config.Analytics`): read the `tbtop-cms-analytics` skill.
- Generated OG images (Settings → SEO → Social, off by default): the look is `Config.OGImage` (an SVG `html/template`, fonts) and a page type's `OGImage() cms.OGTemplate`; pictures go in only through the template's `image` func, and `Data` must return what the image shows (it is hashed into the URL). `go doc cms.OGTemplate`.
- IndexNow (Settings → SEO → Indexing, off by default) sends page writes by itself; a page whose content lives in host tables (a product's price, stock) is sent with `cms.From(ctx).IndexNow(ctx, url)` when that content changes.
- Read `Secret()` settings with `cms.Secret(ctx, key)`; `rc.Setting` returns nil for them.
- React to cms writes with laravel-go model events on the cms row models; the cms has no events of its own.
- After changing a block's props, a page type's fields or a layout, run `cms:blocks:types` and commit the generated TS; CI runs it with `--check`.
- The site's React parts come from npm `@tbtop/cms-client` at the same version as this module (`go/vX.Y.Z` ↔ `X.Y.Z`): bump it in `package.json` with every cms bump; never import them from a cms checkout or a git dependency.
- The site's Inertia client needs `createInertiaApp({ serverHead: true, … })` so the cms's server-rendered SEO head wins.
- A block's way to the site: its Go type (`Kind`, `Form`, a typed `Resolve`) in `Config.Blocks` → `cms:blocks:types` (`--components <folder>` when the components are not in `blocks/` next to the types) → `<Kind>.tsx` exporting `<Kind>` → `blockCatalog`/`blockComponents` from `registry.generated.ts` into `defineCatalog`/`defineRegistry`. Write neither the props schema nor the registry by hand.
- On the site read the `cms` prop through the generated `useCms()`, system page URLs through `useSystemPath("cart")` (never a hard-coded `/cart`: editors rename slugs), contacts through `contactsOf(settings)` and media fields through `<CmsImage>`.
- Seeders and imports write through `site.Pages()`, `site.Layouts()`, `site.SaveSettings`, `site.Entries()` and `site.SourcePages()`, never `db.Table("tbtop_…")`: that skips the forms, the content cache and the audit log.
- Upgrade in dependency order: admin, then cms, then anything built on the cms.
- This skill is installed by `skills:install`; rerun it after upgrading the module, never edit the installed copy.

## 5. Check a page in development

The cms ships no browser. Check how a page looks with a browser MCP server the agent already has (Playwright MCP or Chrome DevTools MCP). If none is connected, ask for one rather than installing a browser into the app.

1. **Content first.** Run `cms.pages.check` (missing names, URLs, SEO texts, required block values, unknown kinds), then `cms.pages.markdown` to read the page as text.
2. **Open it.** A live page opens at its URL. A draft opens at the `preview_url` from `cms.pages.get`: a signed link that needs no admin session.
3. **Look.** Take a screenshot at a desktop and a phone width. Compare it with the design, and with the page before the change when there was one.
4. **Accessibility.** Run axe-core on the open page: inject `axe.min.js`, then `await axe.run()`. Fix every `serious` and `critical` violation. Run Lighthouse (`npx lighthouse <url>`) when performance or SEO scores matter.
5. **Console.** Read the browser console: a block whose props fail its generated schema is dropped and logs an error only in preview or debug mode.

Done when `cms.pages.check` is clean, the screenshots match the design, and axe reports no serious or critical violations.
