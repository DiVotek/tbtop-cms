## Indexing switch and robots.txt

Outside production (`APP_ENV`) robots.txt closes the whole site whatever the switch says.

## Generated social images

The page's own image wins, then the generated one, then the site's default. The look is the host's:
`Config.OGImage` for the site, `OGImage() cms.OGTemplate` on a page type. Pictures go in only through
the template's `image` func, and `Data` must return what the image shows, because it is hashed into the
URL. Read `go doc cms.OGTemplate` before writing a template.

## IndexNow

Works in production only, and only while indexing is on. A page whose content lives in host tables (a
product's price, stock) is not written on such a change: send it with
`cms.From(ctx).IndexNow(ctx, url)`, and call `SourcePages().Touch(ctx, type, ids)` so the sitemap's date and
`dateModified` move too.

## Structured data

Facts only the JSON-LD needs per page (a SoftwareApplication's version, an event's dates) go in the schema
type with `SchemaTypeFields`, not in a page type field. They are stored in `seo.<SeoKey>` and edited in the
SEO tab, or through `schema.fields` in the API.

## SEO report

A day gets a point in the history only when someone opens the report or `cms:seo:snapshot` runs. The cms
does not schedule that command: put it on the host's scheduler, daily.
