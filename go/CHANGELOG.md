# Changelog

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

