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
`cms.From(ctx).IndexNow(ctx, url)`.

## Redirects

Save them through `CMS.SaveRedirect`, never with an insert: it takes a Cyrillic path in either spelling.
