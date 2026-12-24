<!-- Written by TestFeatures from go/internal/features and the code; do not edit. -->

# SEO

`go doc github.com/DiVotek/tbtop-cms/go/cms <name>` has the details of a `Config` field's type, an interface or a function.

## Indexing switch and robots.txt

Close the whole site to search engines, or only some paths.

**On by default**; `seo.indexing_enabled` turns it off.

Outside production (`APP_ENV`) robots.txt closes the whole site whatever the switch says.

- `Config.SEO.RobotsDisallow`: RobotsDisallow are paths robots.txt closes to crawlers on top of the admin path and /login
- `seo.indexing_enabled` (SEO → SEO settings → Indexing; default `true`): Allow search engines to index this site. When off, robots.txt disallows crawling, the sitemap is disabled, and every page gets a noindex meta tag
- `seo.robots_extra` (SEO → SEO settings → Indexing): Extra robots.txt rules. Appended to robots.txt below the rules this site writes itself

## Sitemap

Search engines find every live page, with the date it last changed in each language.

- `Config.SEO.SitemapPerChunk`: SitemapPerChunk is the URLs per sitemap chunk when the editor has not set seo.sitemap_per_chunk (1000, at most 50 000)
- `seo.sitemap_per_chunk` (SEO → SEO settings → Indexing): Sitemap entries per file

## IndexNow

Bing, Yandex and others hear of a changed page within a minute instead of at the next crawl.

**Off by default**; `seo.indexnow.enabled` turns it on.

Works in production only, and only while indexing is on. A page whose content lives in host tables (a
product's price, stock) is not written on such a change: send it with
`cms.From(ctx).IndexNow(ctx, url)`.

- `CMS.IndexNow()`: IndexNow queues urls for the next IndexNow submission, beside the pages the cms queues itself
- `Config.SEO.IndexNowEndpoint`: IndexNowEndpoint is where IndexNow submissions go (IndexNowEndpoint when empty); the editor turns them on under SEO → Indexing
- `seo.indexnow.enabled` (SEO → SEO settings → Indexing; default `false`): Notify search engines of changes (IndexNow). When a live, indexable page is published, changed, unpublished or deleted, its addresses are sent to IndexNow, which shares them with Bing, Yandex and the other participating search engines so they recrawl it quickly. Google does not take part. Nothing is sent while indexing is off

## Title and description templates

Titles and descriptions built from a pattern, for the site or per page type.

- `seo.default_description` (SEO → SEO settings → Titles): Fallback description. Shown on pages with no description of their own
- `seo.description_template` (SEO → SEO settings → Titles): Description template. Placeholders: {description}, {site_name}, {sep}, {parent}, {date}
- `seo.title_separator` (SEO → SEO settings → Titles): Title separator
- `seo.title_template` (SEO → SEO settings → Titles): Title template. Placeholders: {title}, {site_name}, {sep}, {parent}, {date}
- `seo.type_templates.{type}.description` (SEO → SEO settings → Page types): Description template
- `seo.type_templates.{type}.title` (SEO → SEO settings → Page types): Title template

## Descriptions written by the type

A page whose editor wrote no description gets one from its data (a product's name and price).

- `SeoDescribed`: SeoDescribed writes the meta description of a page whose editor wrote none (a product's, from its name and price)

## Social sharing card

The picture and card type a shared link shows when the page has no picture of its own.

- `seo.default_og_image` (SEO → SEO settings → Social): Default social image. Shared links show it when a page has no image of its own
- `seo.twitter_card` (SEO → SEO settings → Social; default `auto`): Twitter card type. How links to this site are presented when shared on X (Twitter)

## Generated social images

Every page without a social image gets one drawn from a template with its title, logo and cover.

**Off by default**; `seo.og.generate` turns it on.

The page's own image wins, then the generated one, then the site's default. The look is the host's:
`Config.OGImage` for the site, `OGImage() cms.OGTemplate` on a page type. Pictures go in only through
the template's `image` func, and `Data` must return what the image shows, because it is hashed into the
URL. Read `go doc cms.OGTemplate` before writing a template.

- `Config.OGImage.Fonts`: Fonts are what a template's font-family may name, besides the built-in Inter (400 and 700, Latin, Greek and Cyrillic)
- `Config.OGImage.Template`: Template is the site's template; nil takes DefaultOGTemplate
- `DefaultOGTemplate()`: DefaultOGTemplate is the built-in OG image
- `OGImaged`: OGImaged is a page type with its own OG image template, in place of Config.OGImage.Template
- `seo.og.color` (SEO → SEO settings → Social): Brand colour of social images. A hex colour such as #2563eb
- `seo.og.generate` (SEO → SEO settings → Social; default `false`): Generate social images. Pages with no social image of their own get one drawn from a template: the title, the site's name and logo, the page's image. An image uploaded to a page still wins

## Structured data

schema.org JSON-LD per page type and block, for rich results.

- `Config.SchemaTypes`: SchemaTypes are every schema.org type the site's pages may publish
- `DefaultSchemaTypes()`: DefaultSchemaTypes are the stock schema.org types, a recipe for Config.SchemaTypes
- `ReplaceSchemaType()`: ReplaceSchemaType is types with the one of t's key swapped for t, or t added when none has it
- `SchemaBlock`: SchemaBlock adds the block's schema.org node to the page's seo.jsonLd, from its resolved props
- `SchemaOpenGraph`: SchemaOpenGraph is the type's Open Graph facts (og:type and the article times); without it a page of the type is og:type website
- `SchemaType`: SchemaType is a schema.org type a page publishes
- `SchemaTypeFields`: SchemaTypeFields is a schema type with fields an editor fills in per page
- `SchemaTyped`: SchemaTyped lists the schema.org types a page of this type may be; the first is the default (a page picks another in seo.schema.type)

## Identity

Who runs the site (a person, an organisation, a local business), for the JSON-LD and the site itself.

**Off** until `seo.identity.type` is changed from `none`.

- `cms.identity-settings` admin page: Identity
- `seo.identity.address.country` (Settings → Site → Identity): Country code. Two-letter ISO 3166-1 code, e.g. UA or US
- `seo.identity.address.locality` (Settings → Site → Identity): City
- `seo.identity.address.postal_code` (Settings → Site → Identity): Postal code
- `seo.identity.address.region` (Settings → Site → Identity): Region
- `seo.identity.address.street` (Settings → Site → Identity): Street address
- `seo.identity.geo.latitude` (Settings → Site → Identity): Latitude. Optional coordinates of the business, published only when both latitude and longitude are set
- `seo.identity.geo.longitude` (Settings → Site → Identity): Longitude
- `seo.identity.legal_name` (Settings → Site → Identity): Legal name
- `seo.identity.opening_hours` (Settings → Site → Identity): Opening hours. One row per group of days with the same hours. Open all day is 00:00–23:59; leave a closed day out
- `seo.identity.subtype` (Settings → Site → Identity; default `LocalBusiness`): Business type. The schema.org type that describes the business best. Choose "Other" to enter one that is not listed
- `seo.identity.subtype_custom` (Settings → Site → Identity): Custom business type. A schema.org LocalBusiness type name, e.g. Bakery — Latin letters only, starting with a capital
- `seo.identity.type` (Settings → Site → Identity; default `none`): Identity type. Adds an Organization, online store, local business or Person structured-data object to every page — search engines may use it for the knowledge panel and local results

## Redirects

Old addresses keep working after a migration or a renamed page.

Save them through `CMS.SaveRedirect`, never with an insert: it takes a Cyrillic path in either spelling.

- `CMS.SaveRedirect()`: SaveRedirect validates in and stores it as a new redirect (id 0) or over id; an id no redirect has is ErrNotFound, checked first
- `Config.AllowedExternalHosts`: AllowedExternalHosts are hosts an editor may redirect to
- `cms.redirects` admin page: Redirects (SEO → Redirects)

## 404 log

Which missing addresses visitors ask for, to turn into redirects.

**On by default**; `seo.not_found.enabled` turns it off.

- `CMS.PruneNotFound()`: PruneNotFound deletes the 404 rows not seen within the retention (seo.not_found.retention_days, 90 by default); how many, and the days kept
- `Config.NoNotFoundPrune`: NoNotFoundPrune leaves cms:not-found:prune off the scheduler, for a host that prunes the 404 log another way or keeps every row
- `Config.NotFoundIgnore`: NotFoundIgnore are path fragments the 404 log drops as scanner noise
- `cms:not-found:prune`: Delete 404 log rows not seen within the configured retention window
- `cms.not-found` admin page: 404 log (SEO → 404 log)
- `seo.not_found.enabled` (SEO → SEO settings → 404 log; default `true`): Record missed paths. When off, requests that resolve to nothing are still 404s — they just stop being recorded in the 404 log
- `seo.not_found.retention_days` (SEO → SEO settings → 404 log; default `90`): Retention (days). Rows not seen within this many days are deleted by the cms:not-found:prune command, which runs once a day unless the host turned that off

## SEO report

Every live page checked for missing titles, descriptions, images and translations, with a daily history.

- `CMS.PageChecks()`: PageChecks are the SEO checklists of the pages ids in the default content locale, by page id, for a host's list of pages (an ecom product's variant pages)
- `CMS.SeoAudit()`: SeoAudit checks every live page; its strings are in locale (the admin's)
- `cms:seo:snapshot`: Capture today's SEO audit snapshot (pages scanned, issue counts)
- `cms.seo-report` admin page: SEO report (SEO → SEO report)

## SEO settings page

Where the editor finds the settings of this area.

- `cms.seo-settings` admin page: SEO (SEO → SEO settings)
