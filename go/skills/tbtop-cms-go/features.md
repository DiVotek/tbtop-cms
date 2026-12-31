<!-- Written by TestFeatures from go/internal/features and the code; do not edit. -->

# What the cms has

A line per feature: what a site gets, whether it is off, and the file to read. The files are in the directory
that `.agents/skills/tbtop-cms-go/scripts/source-path.sh` prints (the module cache of the installed version).
The code and its doc comments are the reference: open the file, or
`go doc github.com/DiVotek/tbtop-cms/go/cms <name>`. Settings and their defaults are in `cms/*settings*.go`.

## Blocks and fields

- **Blocks**: The pieces an editor builds a page from, each a Go type with its React component. `Config.Blocks`, `cms/block.go`.
- **Generated site types**: The frontend build breaks when a block, layout or collection changes shape, not the page. `cms:blocks:types`, `cms/blocks_types.go`.
- **Batched reads**: A page reads each table once, however many blocks ask for its records. `NewSource()`, `cms/loader.go`.
- **Custom field types**: A stored value with its own admin field and resolve (a product picker), reused across blocks. `Config.FieldTypes`, `cms/fieldtype.go`.
- **Shared blocks**: One block placed on many pages and edited in one place. `cms/admin_shared.go`.
- **Layouts**: What wraps a page (header, footer, banner areas), edited once for every page that uses it. `Config.Layouts`, `cms/layout.go`.
- **Collections**: Entries that are not pages (reviews, team members), with the built-in phones, emails and socials. `Config.Collections`, `cms/collection.go`.
- **Media library**: Files and pictures with sizes and alt texts, on a local or remote disk. `Config.MediaDisks`, `cms/media.go`.

## Pages and page types

- **Pages**: The page tree with its editor; host code writes pages through the same rules. `CMS.Pages()`, `cms/host_pages.go`.
- **Page types**: Kinds of page with fields of their own, and what each does in the tree and the pages list. `Config.PageTypes`, `cms/pagetype.go`.
  - **Typed page fields**: The type works out page.fields itself, typed for the frontend. `PageTypeResolver`, `cms/pagetype.go`.
  - **Subtypes**: A variant of a type (a service under article) with its own fields and the base's tree rules. `Subtype`, `cms/pagetype.go`.
  - **Starter blocks**: A new page of the type starts with blocks instead of empty. `PageTemplate`, `cms/template.go`.
  - **Place in the tree and the list**: Which parents a type takes, and its tab on the pages list. `Nesting`, `cms/page_hierarchy.go`.
- **Page pickers**: A field that picks pages: limited to some types, capped, or creating the missing page in place. `PagesOf()`, `cms/page_type_filter.go`.
- **Archive pages**: Tag and topic pages stay out of the index while no page picks them. `ArchiveType`, `cms/page_refs.go`.
- **Source-backed pages**: One page per object the host keeps in its own tables (a product, a listing), written by a sync. `SourceBacked`, `cms/source_pages.go`.
- **System pages**: Pages the site cannot work without (home, errors, search), found by key and not by slug. `Config.SystemPages`, `cms/system_pages.go`.
- **Breadcrumbs through another page**: A page at the root for a short URL shows the trail of its category. `BreadcrumbParented`, `cms/pagetype.go`.
- **Revisions** (on; `Config.Revisions.Off` turns it off): Snapshots of a page's content the editor can go back to. `cms/revisions.go`.
- **Scheduled publishing**: A page goes live and comes down at the times the editor set (Publish at, Unpublish at), with no job to write. `cms/admin_page_status.go`.
- **Drafts over a published page** (off until `Config.Drafts`): Edits of a page the site shows wait in a draft until someone publishes them, or go live at a set time. `cms/page_drafts.go`. Host code (`site.Pages()`) still writes the page itself; shared blocks and layouts have no drafts.
- **Draft preview links**: A signed link shows a page that is not live, without an admin session. `Config.Preview.LinkTTL`, `cms/admin_page_preview.go`.

## SEO

- **Indexing switch and robots.txt** (on; `seo.indexing_enabled` turns it off): Close the whole site to search engines, or only some paths. `Config.SEO.RobotsDisallow`, `cms/site_files.go`. Outside `APP_ENV=production` robots.txt closes the site whatever the switch says.
- **Sitemap**: Search engines find every live page, with the date it last changed in each language. `Config.SEO.SitemapPerChunk`, `cms/site_files.go`.
- **IndexNow** (off until `seo.indexnow.enabled`): Bing, Yandex and others hear of a changed page within a minute instead of at the next crawl. `Config.SEO.IndexNowEndpoint`, `cms/indexnow.go`. Production only, and only while indexing is on.
- **Title and description templates**: Titles and descriptions built from a pattern, for the site or per page type. `cms/seo.go`.
- **Descriptions written by the type**: A page whose editor wrote no description gets one from its data (a product's name and price). `SeoDescribed`, `cms/pagetype.go`. When the data changes and the page row does not (a price, stock), tell the search engines yourself: `SourcePages().Touch` for the sitemap's date, `CMS.IndexNow` for the URL.
- **Social sharing card**: The picture and card type a shared link shows when the page has no picture of its own. `cms/seo.go`.
- **Generated social images** (off until `seo.og.generate`): Every page without a social image gets one drawn from a template with its title, logo and cover. `OGImaged`, `cms/og.go`. A template's `Data` must return all the image shows: it is hashed into the URL.
- **Structured data**: schema.org JSON-LD per page type and block, for rich results. `Config.SchemaTypes`, `cms/schema_types.go`. Facts only the JSON-LD needs per page go in `SchemaTypeFields`, not in page type fields.
- **Identity** (off until `seo.identity.type`): Who runs the site (a person, an organisation, a local business), for the JSON-LD and the site itself. `cms/admin_identity_settings.go`.
- **SEO report**: Every live page checked for missing titles, descriptions, images and translations, with a history of the counts. `cms:seo:snapshot`, `cms/seo_audit.go`. The host schedules `cms:seo:snapshot` itself, daily, or the history has gaps.

## Redirects and the 404 log

- **Redirects**: Old addresses keep working after a migration or a renamed page. `CMS.SaveRedirect()`, `cms/redirects.go`. Save with `CMS.SaveRedirect`, never an insert.
- **404 log** (on; `seo.not_found.enabled` turns it off): Which missing addresses visitors ask for, to turn into redirects. `Config.NotFoundIgnore`, `cms/notfound.go`.

## AI readers of the site

- **llms.txt** (off until `seo.llms_txt.enabled`): A map of the site for AI agents, at /llms.txt. `Config.SEO.LlmsSections`, `cms/site_files.go`.
- **Pages as markdown** (off until `seo.markdown.enabled`): An agent reads a page's text at its URL plus .md, without running the site's JavaScript. `MarkdownBlock`, `cms/markdown.go`.
- **Content signals** (off until `seo.content_signals.enabled`): Tell AI crawlers whether they may index the site, answer from it and train on it. `cms/admin_seo_settings.go`.

## Forms

- **Form blocks**: A validated form whose submissions land in the admin's inbox. `FormHandler`, `cms/formblock.go`. The inbox keeps no files: a request with a `*web.Upload` needs a `Handle` that stores the file on a private disk and saves its path (README, Files in a form).
- **Forms a template draws**: A form on every page of a type (an order form), with no block for an editor to place. `NamedForm`, `cms/named_form.go`.
- **Spam honeypot**: A hidden field drops bots without a captcha. `Config.Forms.HoneypotField`, `cms/cms.go`.
- **Upload limits**: Larger files than the default 16 MiB in a form. `Config.Forms.Limits`, `cms/site.go`.
- **Keep no submissions** (off until `Config.Forms.Discard`): A site that may not store personal data keeps no submissions; its own code takes them. `cms/submissions.go`. Nothing is stored and nothing is sent: give every form block its own `Handle`, or submissions are lost.
- **Retry a failed delivery**: A submission whose notification failed is sent again from its page or from code. `CMS.RetrySubmission()`, `cms/submission_notify.go`.

## Notifications

- **Mail, Telegram and the bell**: The team hears of a submission or a failed backup where it wants to; each admin picks their own. `TelegramNotifiable`, `cms/notifications.go`. A submission goes only to the bell until Mail is ticked. The cms adds the `smtp` mailer (`MAIL_*`), which laravel-go lacks.
- **The host's own notification types**: A new order or booking uses the same settings, channels and recipients. `Config.NotificationTypes`, `cms/notifications.go`.
- **The host's own channels**: Slack, SMS or another channel on the same settings page. `Config.Channels`, `cms/notifications.go`.
- **Replacing a built-in notification**: Another subject, text or set of recipients for the cms's own notifications. `Config.Notifications.FormSubmission`, `cms/submission_notify.go`.

## Analytics

- **Site analytics** (on; `Config.Analytics.Off` turns it off): Page views and leads in GA4 and Meta, from the browser and the server, counted once. `CMS.Track()`, `cms/analytics.go`. Read the `tbtop-cms-analytics` skill first. A page opened by a secret in its address (`?token=…`) names the parameter in `Config.Analytics.PrivateParams`.
  - **Google Analytics 4** (off until `analytics.ga4_id`): Page views and events in GA4. `cms/analytics_settings.go`.
  - **Meta Pixel and Conversions API** (off until `analytics.meta_pixel_id`): Leads reach Meta ads even when the browser blocks the Pixel. `cms/analytics_settings.go`.
  - **Google Tag Manager** (off until `analytics.gtm_id`): A marketer manages the tags; the server-side container is optional. `cms/analytics_settings.go`.
- **Consent banner** (off until `analytics.consent`): Nothing is measured with cookies until the visitor agrees. `ConsentOf()`, `cms/consent.go`.
- **Traffic sources**: Each submission shows which campaign, ad or site its visitor came from. `SourcesView()`, `cms/traffic_sources.go`.

## Admin access and audit

- **Admin users**: Who may use the admin, from the terminal or the Users page. `CMS.IsAdmin()`, `cms/access.go`.
- **Access decided by the host** (off until `Config.IsAdmin`): An app with roles of its own says who is an admin. `cms/access.go`.
- **Section abilities** (off until `Config.Roles`): An editor sees Pages but not Settings or Users. `Config.UserByID`, `cms/abilities.go`. The panel's `Abilities` must define every one of `cms.Abilities`: a missing one closes its section to all, the owner included. The token API and MCP do not ask them. Notifications ask them too, once the cms can load a user: `Config.UserByID`, or the function given to `CMS.MCP`.
- **Sign-in and profile**: The admin's sign-in page and each admin's own name, language, password and notifications. `SignIn()`, `cms/signin.go`.
- **Audit log**: Who changed what and when, in the admin and through the API; the host's records can join. `Audit()`, `cms/audit_host.go`.

## API, MCP and webhooks

- **Pages API** (off until `Config.API.Enabled`): Scripts and other systems read and write pages, settings and collections with a token. `Config.API.PerMinute`, `cms/api_token.go`.
- **MCP for the owner's agent**: The site owner's agent edits the site in the cms's own terms. `CMS.MCP()`, `cms/mcp.go`.
- **The host's own operations**: An operation of the site (orders, bookings) reaches agents and the API like the cms's own. `Config.API.Ops`, `cms/mcp.go`.
- **Webhooks** (off until `Config.Webhooks`): Another system hears of a published page or a new submission, with a signed request. Experimental. `cms:webhook:add`, `cms/webhooks.go`.

## Running the site

- **Backups** (off until `Config.Backup`): The database and the media files copied every day, and a command that loads them back. `cms:restore`, `cms/backup.go`. The default disk is local: set `Disks`. The scheduler must run, and PostgreSQL and MySQL need their dump and client binaries.
- **Site health**: Finds what is set up wrong: scheduler, mail, media disk, backups, system pages. `cms:doctor`, `cms/doctor.go`.
- **What is on and off**: Which of the optional features this site has on, and where each is switched. `cms:features`, `cms/features_command.go`.
- **Content cache** (on; `Config.Cache.Off` turns it off): The site's content reads are kept between requests and dropped on every write. `cms/content_cache.go`.
- **Security headers**: Headers every site response carries; replace or drop any of them. `Config.SecurityHeaders`, `cms/cms.go`.
- **Debug**: Block errors shown on the page in development. `Config.Debug`, `cms/cms.go`.

## Site setup

- **Installing**: Migrations, languages and the first pages in one command. `cms:install`, `cms/install.go`.
- **Languages**: The site's languages, added and switched in the admin without a restart. `Config.Languages`, `cms/languages.go`.
- **Name, logo and favicon**: The site's name per language, its logo and the browser tab icon. `cms/admin_settings.go`. No favicon is generated: the editor uploads one.
- **The host's own settings**: A settings page for values of the site itself, private or read by the frontend. `Config.SettingsGroups`, `cms/settings_group.go`.
- **Translating texts**: The host's and the cms's own strings in another language, or worded differently. `CMS.T()`, `cms/host_lang.go`. In the host's `lang/{locale}.json`: its own texts, and the cms's under `tbtop-cms::`.
- **URL helpers**: Slugs as Laravel makes them per language, and a check that a link is safe to print. `Slugify()`, `cms/slugs.go`.
- **Admin dashboard and client**: The first page of the admin, and the cms's part of its prebuilt frontend. `AdminPlugin()`, `cms/admin_client.go`.
