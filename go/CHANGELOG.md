# Changelog

## v0.5.0 — 2026-12-24

### Breaking changes

- **go:** The MCP agent calls cms operations by path in run, with describe

  Config.API.CodeMode is removed (run is always on); an agent
  that called cms_* tools calls the same names as operations in run, e.g.
  cms_get_page({id}) is cms.pages.get({id}) inside the run tool's code.
- **go:** The cms's operations name rows by id and keys by key, list as the registry does and type their answers

  On the branch's operations (unreleased): cms.settings.get({group})
  is cms.settings.get({key}) (cms.settings.list for the groups), cms.layouts.*({layout})
  take key, cms.entries.save/delete({entry}) and cms.redirects.save/delete({redirect})
  take id, cms.sharedBlocks.get() without id is cms.sharedBlocks.list(), and the lists
  answer {items, more} with where instead of page, per_page and their filters.
- **go:** Cms.pages.list gives pages in brief, with their block kinds and missing SEO texts

  On the branch's operations (unreleased): cms.pages.list items are
  {id, type, status, name, url, blocks (kinds), seo_missing, …}; read a page's
  texts, fields and block data with cms.pages.get.
- **go:** Build on laravel-go v0.5.0

  A host notification sent with site.Notify takes the
  context first, as laravel-go v0.5.0 asks:
  `func (n OrderPlaced) Messages(ctx context.Context, to cms.Recipient) (notification.Messages, error)`.
  A host on the cms needs laravel-go v0.5.0 too (see its docs/upgrade.md#v0-5-0).
- **go:** The cms's strings in laravel-go translations

  Config.Messages is gone. Move each line to the host's
  lang/{locale}.json under "tbtop-cms::" and register the files with
  laravel.Options.Translations:
  `Messages: lang.Messages{"pl": {"forms.submit_failed": "…"}}` becomes
  `{"tbtop-cms::forms.submit_failed": "…"}` in lang/pl.json. A host's
  NotificationType.Label and FieldLabeler.FieldLabels take the context
  first: `Label(ctx context.Context, locale string) string`,
  `FieldLabels(ctx context.Context, in cms.Input, locale string) []cms.FieldLabel`.
  cms/lang callers pass it too: `lang.T(ctx, locale, key)`; lang.Add,
  lang.Messages, lang.Bundled and lang.Locales are gone.
- **go:** The host's strings in laravel-go translations

  Cms.Config.Lang and cms.Lang are gone. Move each
  dictionary line to the host's lang/{locale}.json (passed in
  laravel.Options.Translations): Lang{"uk": {"blocks.faq": "Питання"}}
  becomes "blocks.faq": "Питання" in lang/uk.json. A key of your own needs
  its line in every language, en included, or write the English text where
  it goes ("Questions") and give only the other languages. site.T takes the
  context first: site.T(ctx, locale, key, pairs...). rc.T reads the page's
  language, else APP_FALLBACK_LOCALE (no longer the site's default
  language). The start no longer checks the dictionaries.
- **go:** The cms's strings under tbtop-cms::, beside tbtop-admin::

  A host's lang/{locale}.json lines for cms strings move
  from "cms::key" to "tbtop-cms::key" (unreleased since f9352b4).

### Features

- **go:** Operations declared through the admin's mcp.Ops groups
- **go:** The MCP instructions point at describe() for every namespace; pin admin 930c9b0
- **go:** Site.MCP serves the operations as the host's HTTP API (mcp.Config.Routes)
- **go:** The cms mounts its operations' HTTP API itself, apart from site.MCP
- **go:** One block's change, a page created with its blocks, describe of the kinds asked
- **go:** Site form errors in the page's language
- **go:** One cms string for each repeated label
- **go:** Build on tbtop admin main (70220132)
- **go:** The admin's words for the actions every page shares

### Fixes

- **go:** Pin the admin whose agent ops keep text as text and hide writes from a --read token
- **go:** Add each cms operation as a read or a write, on the admin that checks schema ops' keys
- **go:** Pin the admin whose op refusals without a status answer 403
- **go:** A package's operations refuse a token whose user lost cms access
- **go:** Cms.pages.markdown's answer type names its status
- **go:** A host Lang key that is a cms string points at the lang files
- **go:** Build on tbtop admin main (1773b430), its uk of Laravel's messages
- **go:** A page's modified date follows its language and its list

### Documentation

- **go:** The MCP server's instructions say describe of a namespace is an index

## v0.4.0 — 2026-12-22

### Features

- **go:** The title suffix skips a title that names the brand, site.name per locale
- **go:** API page writes take published_at and unpublish_at, and an API page goes after its siblings
- **go:** Cms:audit:prune keeps a year of the audit log, daily on the scheduler
- **go:** Site health and cms:doctor check the backups
- **go:** Typecheck fails when the cms prop drops a key @tbtop/cms-client reads
- **go:** The pages list orders siblings as the site does, by sort order
- **go:** A block moves up or down in the page and layout editors
- **go:** GET media and cms_list_media read the media library
- **go:** The entries API pages like the pages API and filters by status and updated_since

### Fixes

- **go:** API and host writes check translations in the site's default language
- **go:** API and MCP rich text opens in the admin editor
- **go:** SEO settings save with a blank sitemap size or 404 retention
- **go:** One Telegram message for a chat both linked and listed
- **go:** Settings forms show chats saved as a string and unset SEO switches
- **go:** Site health counts admins' own mail and Telegram as recipients
- **go:** A translation alone, changed in a held block, is stored
- **go:** Run cms_run on moejs, whose heap limit holds

## v0.3.0 — 2026-12-18

### Features

- **go:** Cms:blocks:types --components reads the block components from another folder
- **go:** Site client helpers: CmsImage, contactsOf, useCms and useSystemPath
- **go:** Host code writes layouts, settings and collection entries as the API does
- **go:** The dashboard's alerts: what is wrong on top, closable for the session
- **go:** The dashboard drops its «Site settings» button
- **go:** IndexNow tells Bing and Yandex about public page changes
- **go:** IndexNow also sends pages whose schedule went by and editors' redirects
- **go:** SourcePages.Touch moves the lastmod of source pages whose objects changed

### Fixes

- **go:** One broken source of the dashboard's alerts no longer takes the dashboard down
- **go:** The dashboard's alerts reuse the health checks' outcome for two minutes
- **go:** A Telegram link from the profile lives 30 minutes, and its hint says not to share it
- **go:** A scheduled page reports its publish time as its last change in the sitemap and dateModified
- **go:** A page's modified date moves only on a real change, and with the shared blocks it shows

### Documentation

- **go:** The tbtop-cms-go skill walks a block to the site and names the host write calls

## v0.2.0 — 2026-12-17

### Features

- **go:** Publish the site client as npm @tbtop/cms-client
- **go:** MCP tools for redirects; Settings → Identity as the settings group "identity"
- **go:** A system page's slug changes through the API, MCP and site.Pages
- **go:** Cms.MediaImage gives every variant by its profile name
- **go:** The pages API checks page refs and takes every type field
- **go:** Generated OG images drawn from an SVG template
- **go:** A linked media item (admin.LinkMedia) renders from its own URLs (#384)
- **go:** A PATCH of a page changes its subtype, parent and is_indexable, as the editor does
- **go:** A shared block placed through the API or MCP takes its kind from the shared block
- **go:** A category's page answer lists its starter_blocks, so an agent sees what a new child starts with
- **go:** Form submissions through the API and MCP, for a token issued with --submissions
- **go:** A schema type declares fields an editor fills in per page (cms.SchemaTypeFields), in the SEO tab, the API and MCP
- **go:** A page type names the page its breadcrumbs go up through
- **go:** ZodModule types a package's own JSON answers with the block types' converter
- **go:** Cms.LocalesOf and site.MediaImages read the page from a context made from rc
- **go:** Keep where visitors came from, and one consent check for tracking
- **go:** TrackSearch sends how many results the search found
- **go:** Source pages take their slug from their object; redirects for retired source pages (#387)
- **go:** The dashboard drops Refresh and View site
- **go:** A host logs its own records to the audit log
- **go:** The admin menu in content, SEO, settings and system; settings groups as tabs of one page
- **go:** The site's settings page takes identity, languages, analytics and notifications as tabs
- **go:** Each admin links their own Telegram in the profile
- **go:** Each admin picks which notifications reach them and on which channel
- **go:** A notification type ticks the buyer's mail apart from the team's

### Fixes

- An error page with no blocks shows its heading
- **go:** Cms:install keeps one default language; system pages carry a subtype
- **go:** A host's model write of a page or another content row flushes the content cache
- **go:** The pages API accepts <br> in a richtext value
- **go:** Robots.txt closes the whole site when APP_ENV is not production
- **go:** The API and MCP accept pre, code, b, i, s and u in a richtext, so a body read writes back
- **go:** Pin the admin at tbtop main 2440ac9, not the unmerged branch commit 21f90f2
- **go:** Analytics.ts replays the server's events from Inertia's flash event, so a form that posts back to its own page sends its lead
- **go:** No redirect leads a page's path to itself with a query
- **go:** The admin names notification channels and form kinds in its language
- A page's slug is transliterated by its own language
- **go:** The block picker names its groups and the stock blocks in the admin's language

### Documentation

- **layout:** Note unifying how a host customises built-ins in the backlog
- **go:** Rename the built-in system pages from a host seeder

## v0.1.0

- First tagged release of the Go module. Install with `go get github.com/DiVotek/tbtop-cms/go@v0.1.0`.

