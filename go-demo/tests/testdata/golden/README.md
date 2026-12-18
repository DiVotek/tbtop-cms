# Golden fixtures

What the cms answers for a known database. `go-demo/tests/golden_test.go`
loads `input.json`, replays each request and compares its response with the
recorded one. They were first recorded from the PHP package `tbtop/cms`
(its Pest files `tests/Golden` live in
[DiVotek/tbtop-cms-php](https://github.com/DiVotek/tbtop-cms-php)); Go owns
them now. A change that means to alter an answer rewrites the cases that
differ:

```bash
cd go-demo && UPDATE_GOLDEN=1 GOTOOLCHAIN=auto go test ./tests/ -run Golden
```

It rewrites the response (status, the compared headers, the body; an
Inertia visit's `component`, `url`, `props`) and the pinned columns of the
`db` rows, then the diff goes in the same commit. A new case, a new
scenario or a changed row count is written by hand. The sections below
keep the format and the PHP host the cases were recorded on.

## Layout

```
fixtures/<scenario>/
  input.json      the database the scenario starts from
  <case>.json     one request and its response
```

One scenario = one Pest file `tests/Golden/<Scenario>GoldenTest.php`, which
seeds the rows and names the cases.

## `input.json`

```json
{ "format": 1, "now": "2026-01-15T10:00:00+00:00", "tables": { "tbtop_pages": [ {…row…} ] } }
```

- `now`: the frozen clock every request ran at. Use it as "now" when
  replaying (live/scheduled checks, `dateModified`).
- `tables`: every non-empty `tbtop_*` table, rows ordered by their first
  column, values exactly as SQLite stores them: JSON columns are JSON
  **strings**, booleans are `0`/`1`, timestamps `Y-m-d H:i:s` in UTC.
  Left out: `tbtop_page_revisions` (history, never read to render) and the
  `internal.*` settings rows (migration bookkeeping). A scenario that needs
  host tables adds them (`users`, Sanctum's `personal_access_tokens`).

## `<case>.json`

```json
{
  "format": 1,
  "request": { "method": "GET", "uri": "/uk/pro-nas", "headers": { "X-Inertia": "true" }, "body": {…} },
  "response": { "status": 200, "headers": { "content-type": "…" }, "body": … },
  "db": { "tbtop_form_submissions": [ {…row…} ] }
}
```

- `response.headers` keeps only `content-type`, `location`, `link`,
  `x-robots-tag` and `cache-control`. A redirect keeps an empty body: `location` is the answer.
- `response.body` is the decoded JSON for a JSON response (an Inertia
  visit: `{component, props, url, version, sharedProps}`), otherwise the
  raw text (markdown, XML, `llms.txt`).
- Compare JSON structurally, but keep empty objects (`{}`) apart from empty
  lists (`[]`): the client tells them apart.
- `db` (only on a request that writes): the named tables in full after
  the request, same encoding as `input.json`. Cases run in file order
  within a scenario, on one database, so a write shows up in later cases.
  The order is the order of the scenario's Pest file.
- Base URL is `http://localhost`.
- A command case has `request.method` `COMMAND`, the command line as
  `uri`, the exit code as `response.status` and the tables it wrote under
  `db`. A port runs it first, on the scenario's database: the reads after
  it see its rows. Ids it generated (block ULIDs) compare as aliases: the
  first sighting pairs PHP's id with the port's, every later one must agree.

## The host

The scenarios run on one host app (`tests/Golden/GoldenTestCase.php`); a
port needs its equivalent:

| What | PHP | Notes |
|---|---|---|
| Locales | rows in `tbtop_languages` | `en` default, `uk` second |
| Blocks | `Tbtop\Cms\Block\Blocks\HeroBlock` (`Hero`), `ContactForm`, `Workbench\App\Blocks\FaqBlock` (`faq`) | an unknown kind is dropped, an inactive block too |
| Page types | built-in `page`, `category`, `article` + `tests/Golden/Host/LandingType.php` (`landing`) | `landing` names the `promo` layout |
| Layout | `tests/Golden/Host/PromoLayout.php` (`promo`) | `tagline` translatable text + `banner` blocks field (row `promo.banner`) |
| Shell | `Tbtop\Cms\Layout\BuiltIn\DefaultShell` | `header_links`, `footer_links`, `copyright` |
| System pages | `system-pages` only: `tests/Golden/Host/SearchPage.php` (`search`), `CartPage.php` (`cart`) | `search`: slug `find`, a `faq` block, layout `promo`; `cart`: type `landing`, slug from its name, not indexable |

## Scenarios

| Scenario | Covers |
|---|---|
| `blog` | home (system page `home`) with Hero + ContactForm; category `blog` with a published, a noindex, a draft and a scheduled article; a redirect; en + uk. Pages, three 404s, the redirect, `.md` and `Accept: text/markdown`, sitemap index + chunk, robots.txt, llms.txt, a form submission (valid with the stored row, invalid 422) and the pages API (token, list, show, locales, type fields, create). API token: `Authorization: Bearer 1\|golden-token` (category 10, every action) |
| `system-pages` | the host's `search` and `cart` beside the built-ins: `cms:system-pages` on an empty site (rows and slugs it creates, en + uk), then the pages in Inertia (`cms.systemPages`, layout, noindex) and markdown |
| `landing` | one page of a type with a Layout, en + uk: Inertia page props (incl. shared `cms`, `errors`), Hero/FAQ/inactive/unknown blocks, layout and Shell data, SEO + JSON-LD; the page's markdown |
