<!-- Written by TestFeatures from go/internal/features and the code; do not edit. -->

# Redirects and the 404 log

`go doc github.com/DiVotek/tbtop-cms/go/cms <name>` has the details of a `Config` field's type, an interface or a function.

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
