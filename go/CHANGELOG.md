# Changelog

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

