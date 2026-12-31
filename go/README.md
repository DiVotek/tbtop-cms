# tbtop/cms for Laravel for Go

A port of `tbtop/cms` to [Laravel for Go](https://go.laravel.com) (`go.laravel.com`),
with the Go admin from `github.com/DiVotek/tbtop/packages/go`. The PHP package
lives in [DiVotek/tbtop-cms-php](https://github.com/DiVotek/tbtop-cms-php).
`go-demo/tests` replays golden fixtures (`go-demo/tests/testdata/golden`),
first recorded from PHP and now Go's own: `UPDATE_GOLDEN=1` rewrites the
cases a change means to alter.

Needs Go 1.27.1 (`GOTOOLCHAIN=auto` fetches it). Targets Linux (hosts) and macOS (development); Windows is not supported.

The API reference is the doc comments: `go doc github.com/DiVotek/tbtop-cms/go/cms` starts with
an overview, every exported name is documented (a test keeps it so) and `cms/example_test.go` is a
runnable host setup. This README is the long-form guide. For agents,
[`skills/tbtop-cms-go`](skills) points them at `go doc` for the installed version; `laravel skills:install` writes it into the
app's `.agents/skills/`.

```go
cms.New(cms.Config{
	Blocks:      []cms.Block{blocks.Hero{}, blocks.ContactForm{}, Spotlight{}, Faq{}},
	PageTypes:   append(cms.DefaultPageTypes(), Landing{}),
	SchemaTypes: cms.DefaultSchemaTypes(),
	Layouts:     []cms.Layout{Promo{}},
})
```

A block is `Kind()` and `Form(s)`. Its props are the form's fields resolved
by kind, unless it has a `Resolve` method, which the cms finds when it starts:

```go
type SpotlightFields struct {
	Heading string  `json:"heading"`
	Product int64   `json:"product"`
}

type SpotlightProps struct {
	Heading string   `json:"heading"`
	Product *Product `json:"product"`
}

func (Spotlight) Resolve(rc *cms.ResolveContext, in SpotlightFields) (SpotlightProps, error)
```

`in` is the stored values (in the page's locale) decoded by json tag; each
tag must name a field of the form, or `cms.New` fails. A form built at runtime
takes `cms.Input` instead. A wrong signature fails the start with the block's
name; a misspelled method name (`Reslove`) does not, and the block resolves
its fields. `nil` or an empty list leaves the block out of the page, its
markdown and its schema, without a warning; an error leaves it out with one.
`Resolve` runs concurrently with the page's other blocks, so guard any state
they share.

A field type (`Config.FieldTypes`) is a stored value with its own resolve:
`Kind()`, `Field(s, name) F` (F the admin field it builds) and
`Resolve(rc, v cms.Value, f admin.Field) (P, error)`, both checked when the
cms starts. `cms.Field[Products](s, "products")` builds it typed as F, so
`.Label("Products").Required()` chain on. P is what `cms:blocks:types`
prints for the frontend.

`cms:blocks:types` writes the zod schema and TS type of every block's props
to `resources/js/cms/blocks.generated.ts` (`--path` to move it), the same
file PHP `cms:blocks:types` writes: a block with `Resolve` from its props
type (a pointer is `.nullable()`, `omitempty` `.optional()`, structs and
slices spelled out), a block without from its form, each field as the cms
resolves it and a field type by its `Resolve`'s prop type. With a `blocks/`
folder next to the file, or the folder `--components` names (components kept
elsewhere, `resources/js/blocks`), it also writes `registry.generated.ts`
(the catalog and the `<Kind>.tsx` components); a block without its component
is left out with a warning, and the site drops it when it draws a page
(`BlockTypesFor` in code). `--check` exits 1 when a file is stale,
for CI. Return `[]T{}`, not a nil slice: nil is `null` on the wire and fails
the schema. Next to it goes `pages.generated.ts`: a page variant per type
and subtype (`cmsPage`, `pageProps`, `PageOf<K>`), its `fields` from the
type's form, or from the struct a typed `ResolveFields(rc, in YourFields)
(YourPageFields, error)` returns (found and checked at start like a block's
`Resolve`; a map result leaves them open, `z.looseObject`). Its output is
PHP's for the same types (a test holds the two together), but for
`page.layout`, typed by the generated layouts.

The third file, `cms.generated.ts`, types the rest of what the site gets,
each from its Go definition the same way, so a renamed field breaks the
frontend build rather than a page: a layout's data (`page.layout.data`,
`cms.shell.data`; `LayoutData`, `cmsLayout` narrowed by key) from the struct
its typed `ResolveData(rc, in YourFields) (YourData, error)` returns, else its
fields, a block list field as a `renderSpec`; a collection's entry
(`ReviewsEntry`) from its typed `ResolveEntry` the same way, else its fields;
a public settings group (`ShopSettings`) from its fields, Secret() ones left
out; and the `cms` prop itself (`CmsProp`: `settings` with `site.*`, the
contacts and each public group, `shell`, `locale`, `languages`,
`systemPages` by `SystemPageKey`). `withCmsLayouts<LayoutData>(Page, {shell,
layouts})` then types each layout component's `data`.

A package or host with a JSON API of its own types its client with the
same converter: `cms.ZodModule("shop:types", map[string]any{"Cart":
cart.View{}})` returns a module of `export const cart = z.object({…})` and
`export type Cart`, which its own command writes. Pass the structs answers
are built from, not models. A type that writes its own JSON implements
`cms.ZodSchemer` (`ZodSchema() string`, e.g. `"z.string()"`), or it is
`z.unknown()` here and in the generated block types.

A block or field type that reads records goes through a source, so a page
reads each table once however many blocks and repeater rows ask:

```go
var products = cms.NewSource(func(ctx context.Context, ids []int64) (map[int64]Product, error) {
	rows, err := model.Query[Product]().WhereIn("id", ids).Get(ctx)
	...
})

p, ok, err := rc.Load(products, id)
m, err := rc.LoadMany(products, ids)
```

The page's blocks, their fields and repeater rows resolve on their own
goroutines; a `Load` waits until every one of them is waiting or done, then
each source fetches the keys asked for in one query (the sources of a wave in
parallel, one after another inside a transaction). A key is fetched once per
request, a missing record included; a lookup that needs a loaded record (a
product's category) goes in the next wave. Pages, paths, media and shared
blocks load the same way, and the page, its layout and its shared blocks share
the cache. Call `Load` on the goroutine the cms runs `Resolve` on: from a
goroutine `Resolve` starts itself it returns `cms.ErrLoadOutsideResolve`
(load the keys together with `LoadMany`). A cancelled request wakes every
waiting `Load` with the context's error; a panic in one block is logged and
leaves only that block out.

Besides the page (`rc.Page`, `rc.Field`), the locale and the lookups, a
block, a field type or a type's `ResolveFields` reads:

- `rc.Query("page")`: a query parameter of the site request (`?kind=news`,
  `?page=2`), "" when missing. `rc.Request()` is the `*web.Request` itself;
  both are empty when the cms resolves outside a site request (the SEO
  report, the sitemap, llms.txt).
- `rc.Setting("shop.currency")`: a setting for the request: the stored
  value, else its field's default in a registered group, a translatable one
  in the locale. It reads private groups too (a schema type reaches it as
  `sc.Context().Setting(…)`); a `Secret()` field is nil here, read it with
  `cms.Secret`.
- `rc.PageText("heading")`: a translatable text of the rendered page (name,
  title, heading, summary) in the locale, else the default locale; false
  when blank or on a layout. `rc.PageBodyHTML()` is its Body as HTML, with
  the same fallback. `rc.RichtextHTML(value)` is any stored richtext as
  HTML (a `cms.Richtext` field resolves through it).
- Pictures in rich text: the page Body inserts them from the media library
  (toolbar Image, `/image`, drop or paste); a host field opts in with
  `s.Richtext("text").Images()`. A picture is stored as
  `{"type":"image","mediaId":12,"alt":"…"}` and renders as
  `<figure><img src srcset width height alt loading="lazy" data-media-id></figure>`
  from the media item as it is now; the item's alt when the node has none.
  The pictures of every richtext a request renders load in one media query
  with the blocks' own media. The API reads and writes them as
  `<img data-media-id="12" alt="…">`.
- Away from a page (a JSON route, a mail): `site.MediaImages(ctx, ids)` gives
  library items as the same `cms.MediaImage` as `rc.MediaImage` (src, srcset
  of the smaller copies, size, alt, and `variants` by profile name, crops
  included: `image.Variants["card"].URL`) in one query; `site.MediaImage(ctx, id)`
  for one. `site.MediaFiles(ctx, ids)` is the original's URL and mime only.
  Given `rc`, or a context made from it, `MediaImages` reads with the page's
  other loads, so one helper serves a block and a JSON route.
- `cms.LocalesOf(ctx)` is the locales (`Locale`, `Fallback`) of the page `ctx`
  resolves, `rc` or a context made from it (`context.WithValue(rc, …)`);
  false in a JSON route, where the helper picks the language itself.
- `rc.RequestedPage()` and `rc.Paginate(page, pages)` page a list that is
  not pages (entries a block reads from its own tables): `?page=` as a
  positive integer, else 1, and the page of how many the rendered page
  shows, so page 2 and on get their `?page=N` canonical and a number past
  the last answers 404, as `rc.ChildrenPaged` does.
- `rc.NoIndex()` marks the rendered page noindex for this request, its
  canonical unchanged: for a block that filters its list by the query
  (`?color=red`), so the filtered views stay out of the index.
- `rc.Identity()`: who runs the site (Settings → Identity) in the
  rendered locale, as the JSON-LD claims it: `Kind`, `SchemaType`, `Name`
  (else the site name), and for an organisation `LegalName`, `Logo` and
  `Address` (translated, `Country` only as a valid two-letter code), for a
  local business `Geo` and the valid `OpeningHours` rows, days in week order.
  Read once per request. Phones, emails and socials are the contacts
  collection: `rc.Collection(cms.PhonesKey)`.
- `cms.Slugify(text, language)` is PHP `Str::slug(text, '-', language)`,
  transliterated per language as Laravel does (uk "Щастя" → `shchastia`,
  ru → `schastya`, en → `shhastia`); "" keeps the letters as typed. Pass
  `rc.Locale()` for a heading anchor so links to a section match the PHP
  site's. The tables are `cms/ascii_languages.go`, checked against the PHP
  samples in `cms/testdata/slugify.json`.

A page's breadcrumbs (the `breadcrumbs` prop and the BreadcrumbList
JSON-LD) are home, its live ancestors and the page. A type whose pages sit
at the root for a short URL but belong under another page names that page
with `BreadcrumbParent(rc, page) (pageID int64, ok bool, err error)`
(`cms.BreadcrumbParented`): a shop's `/blue-mug` gets Home / Mugs / Blue mug.
The trail goes on from there as usual, and a child of such a page goes the
same way; `ok` false keeps the parent.

A `cms.Pages` type field picks pages; the picked page reads, in turn, who
picks it from the `tbtop_page_refs` index (PHP `Cms::referencedBy*`), say a
topic listing the services tagged with it:

```go
func (Topic) ResolveFields(rc *cms.ResolveContext, in cms.Input) (TopicFields, error) {
	list, err := rc.ReferencedByLinksPaged(rc.Page, "topics", cms.Paging{From: "service", PerPage: 20})

	return TopicFields{Services: list.Items, Pagination: list.Pagination}, err
}
```

- `rc.ReferencedBy(page, field, from)` is the live pages whose type field
  `field` holds `page` (`from` "" for any type, else a type or subtype key),
  by sort order, then name in the locale (natural order), then id;
  `rc.ReferencedByLinks` the same as the `{id, name, url}` list a pages
  field resolves to (a page without a name or slug in the locale left out).
  The lookups of a wave share one query, so a list of tags each asking for
  its articles reads the index once. A nil page gives an empty list.
- `rc.ReferencedByPaged(page, field, cms.Paging{...})` and
  `rc.ReferencedByLinksPaged` return one page of them, newest first
  (`published_at`, none last, then id), with `Pagination{Page, Pages,
  Total, PerPage}`; `rc.ChildrenPaged(page, paging)` and
  `rc.ChildrenLinksPaged` do the same for a page's live children.
  `PerPage` 0 is 20. `Page` 0 reads `?page=` (a positive integer, else 1)
  when the archive is the rendered page's own; on it, page 2 and on get
  `?page=N` on `seo.canonical` and `seo.ogUrl`, and a number past the last
  page answers 404. The head of those pages has no hreflang; `seo.alternates`
  keeps the first page in each language for a language switcher, and
  `seo.paged` is true: a host that writes hreflang from the prop itself skips
  it then. Another page's archive (a sidebar) and a given `Page`
  start where told and leave the canonical alone.
- `rc.Children(page, from...)` and `rc.PagesOf(types...)` list live pages
  unpaged, for a menu or a grid: a page's children, or every page whose
  type or subtype is one of `types` (`rc.PagesOf("solutions", "cases")`;
  none given is none). `from` keeps only children of those types or
  subtypes. Order as `ReferencedBy`; `rc.ChildrenLinks` and
  `rc.PagesOfLinks` give `{id, name, url}` links. The lookups of a wave
  share one query each.
- Only type fields are indexed, not a pages field inside a block;
  `cms:page-refs:rebuild` rebuilds the index.

**The page head.** The cms puts the page's SEO into the response head on the server
(`go.laravel.com/head`), so crawlers read the title, canonical, hreflang,
Open Graph and JSON-LD on the first visit, with or without SSR. Laravel for
Go ships the same tags as the Inertia `head` prop; turn on `serverHead` so
client visits keep them current:

```tsx
createInertiaApp({ serverHead: true, resolve, setup });
```

`<CmsHead>` (and `<CmsPage>`, which renders it) steps aside when the page
has that `head` prop, so the SSR HTML holds one head, not the server's and
CmsHead's under different `data-inertia` keys. Without `serverHead` the
client drops the server's tags on its first render: the HTML crawlers fetch
keeps them, a JS-rendering crawler does not. One difference from PHP:
`og:locale:alternate` names the first other language only (the head keeps
one tag per meta name).

**Title and site name.** Without a title template the `<title>` is the page's
title and `seo.title_suffix` (`"- Acme"`), unless the title already names the
suffix's text (`Acme`, separators trimmed) as a whole word, in any case; an
empty title gives that text alone. A template (`seo.title_template`,
`{site_name}`) renders as written; `{date}` is a live page's publication date,
"December 5, 2026", in English and Ukrainian, and in another language with
`tbtop-cms::dates.long` and `dates.months.1`…`12` in the host's `lang/{locale}.json`
(`2026-12-05` without them). `site.name`, `seo.identity.name` and
`seo.title_suffix` are a string or a map by locale (`{"uk": "Акме", "en":
"Acme"}`), read in the page's locale, else the default one: in
`og:site_name`, the JSON-LD, `{site_name}`, the OG image, llms.txt and
`rc.Identity()`. `cms.settings['site.name']` is always the page locale's
string. The panel, Telegram and the API's describe read the default locale's.
A string sent for a translatable setting (`"site_name": "Acme"` through
`site.SaveSettings` or the API) is the default locale's. `og:title` carries no
suffix: a host that wants one adds it with `head.Merge`.

**IndexNow.** Settings → SEO → Indexing → "Notify search engines of changes"
(off by default) sends the URLs of a changed public page to IndexNow, which
passes them to Bing, Yandex and the other engines that take part (Google does
not). A page is sent, in every locale it has a path in, when it is public
(published, live, indexable, not trashed) after a write or was before it:
published, edited, renamed (the old URL too, for its redirect), unpublished,
trashed, set to noindex, and when its scheduled publish or unpublish time
goes by (a scheduler task each minute). An editor's redirect sends its from
address when it is made, changed or removed. Drafts and error pages never. Only while indexing is
on and `APP_ENV` is production. The key is generated once and served at
`/{key}.txt`. Writes queue rows in `tbtop_indexnow_urls`; the
`tbtop-cms.indexnow.submit` job is debounced (30 s, at most 5 min), so a
bulk import is one request, and retries 429/5xx. On the sync queue driver it
runs in the request, and a failure is only logged. The tab and `cms:doctor`
show the last answer. A page whose content lives outside its row (a product's
price or stock) is not written on such a change; the host sends it itself:

```go
cms.From(ctx).IndexNow(ctx, "/shop/plaid") // a path or an absolute URL; nothing while IndexNow is off
```

`SEOConfig.IndexNowEndpoint` replaces `https://api.indexnow.org/indexnow`.

**Drafts over a published page.** `cms.Config{Drafts: true}` (off by default)
keeps the edits of a page the site shows apart until they are published. In
the editor "Save draft" fills the draft and leaves the site as it is,
"Publish" puts every language of it live at once, "Discard edits" drops it
(it stays in Revisions) and "Unpublish" takes the page down and keeps it. An
admin sees the draft at `?draft=1`, a guest through the editor's signed
preview link. A draft is one row per page in `tbtop_page_drafts`; the page's
own row does not change, so the cache, IndexNow and model listeners hear
nothing until the publish. A page that is not published yet saves as before.
"Publish the edits at" on a draft has them go live by themselves: the cms's
schedule publishes due drafts every minute (so `schedule:run` must be on cron),
late ones too, and the page's own `published_at` stays. Edits that cannot go
live then leave the site as it is: the draft loses its date, the editor shows
why and the staff get `page.publish_failed` (Settings → Notifications). They
are held back by a missing name, a value the editor's form refuses, a page
that is off the site by then, or a change made on the page itself since the
draft was saved (a new date takes that change as known). A gap the live page
already has holds nothing back. Restoring a revision over a draft keeps the
draft in Revisions.
The API and MCP write the draft too (see [Pages API](#pages-api)); host code
(`site.Pages()`, `site.SourcePages()`) writes the page itself. Shared blocks
and layouts have no drafts; a shared block placed only in a draft counts as
used. Turning `Drafts` off leaves stored drafts alone, and `cms:doctor` says
how many there are.

**Generated OG images.** Settings → SEO → Social → "Generate social images"
(off by default) gives every page without a social image of its own a PNG
drawn from an SVG template: the title, the site's name, logo and brand colour,
the page's cover. og:image is then the page's own image, else the generated
one, else the site's default. The URL (`/_cms/og/{locale}/{page}/{hash}.png`)
carries a hash of what the image shows: its first request renders it (resvg in
wasm, pure Go, ~1 s for the first image of a process, then 40–600 ms) and stores
it on the media disk under `tbtop-cms/og/{page}/`, one per language; a new title
is a new URL, which social networks fetch again, and an old one answers today's
image. A page taken off the site shows none. The image sets no cookie, so a CDN keeps it; a
draft's preview gets a signed URL. The look is the host's:

```go
cms.Config{OGImage: cms.OGImage{
	Template: &cms.OGTemplate{SVG: siteSVG},   // nil: cms.DefaultOGTemplate()
	Fonts:    []cms.Font{{Family: "Manrope", Weight: 700, Data: manropeBold}},
}}

// A page type with its own template; Data's result is .Extra.
func (Article) OGImage() cms.OGTemplate {
	return cms.OGTemplate{SVG: articleSVG, Data: func(rc *cms.ResolveContext) (any, error) {
		return map[string]any{"ReadTime": readTime(rc.Fields)}, nil
	}}
}
```

A template is an `html/template` SVG with a width and height on its root
(`go doc cms.OGTemplate` lists `.Title`, `.Site`, `.Image`, `wrap`, `image`):

```svg
<svg xmlns="http://www.w3.org/2000/svg" width="1200" height="630">
  <rect width="1200" height="630" fill="{{.Site.Color}}"/>
  {{range $i, $line := wrap .Title 64 1040 3 "700"}}
  <text x="80" y="{{add 220 (mul $i 78)}}" font-family="Inter" font-weight="700" font-size="64" fill="#fff">{{$line}}</text>
  {{end}}
  {{with image .Image 520 550}}<image x="640" y="40" width="520" height="550" href="{{.}}" preserveAspectRatio="xMidYMid slice"/>{{end}}
</svg>
```

The renderer reads no file and no URL: pictures come in through `image`, as
data: URLs scaled down in Go. `go/bin/build-og-wasm` rebuilds the renderer from
`cms/ogwasm` (Rust); Inter is OFL (`cms/ogfonts/OFL.txt`).

`Kind()` is stored in every page and names the React component, so it stays
explicit. `Label()` is optional: without it the admin shows the kind as words
(`productSpotlight` is "Product Spotlight", as PHP `Str::headline`).

`*cms.CMS` is a `laravel.Package`: list it in `laravel.Options.Packages`.
It is also an `admin.Package`: listed in the host panel's `Packages`, it adds
the cms pages (pages and their editor, redirects, layouts, shared blocks,
the media library, site, SEO and settings-group pages) and the cms gate to
that panel. The media library is tbtop/admin's (`admin.MediaLibraryPage`
under Content, its API under `{prefix}/api/media`, its tables created by the
cms migrations): the cms sets `Panel.Media` to the defaults unless the host
set it:

```go
site := cms.New(cms.Config{...})
panel := &admin.Panel{Prefix: "/admin", Driver: admin.SQLDriver{}, Packages: []admin.Package{site}, ...}

laravel.Options{Packages: []laravel.Package{site, admin.New(panel)}}
```

Where the host leaves them unset, the cms gives the panel PHP's look: the
"TableTop CMS" brand, `admin.NavTopbarSidebar`, compact density and full
content width; the host's own `Brand`, `Navigation` and `Appearance` win.

The host owns its users (`auth.Session`, `Panel.User`). Since laravel-go v0.3.0 the
host's user type implements `auth.Authenticatable` (`AuthIdentifier`, `AuthPassword`,
`AuthRememberToken`, value receivers; see `go-demo/models/user.go`). `AuthIdentifier`
is the id as text: `strconv.FormatInt(u.ID, 10)` for an integer key, the id itself for
a UUID or ULID one. Any other text signs everyone out and the cms reads it as the user
id (`auth.ID`) for profiles, revisions and the audit log. The cms adds PHP's
sign-in page at `{prefix}/login` and signs out with `auth.Logout`; a host with
its own page sets `Panel.LoginPath`. The cms gate (`Panel.Gates`) lets in only users with a
`tbtop_user_profiles` row and answers 403 to anyone else. `cms:admin:create EMAIL [--name] [--password]`,
`cms:admin:grant EMAIL` and `cms:admin:revoke EMAIL` manage them on
`Config.UsersTable`; the first admin is the owner and is never revoked.
For an existing user `cms:admin:create` only grants access and says the
password is unchanged; `cms:admin:password EMAIL` sets a new one (typed
without echo, or generated and printed once when left empty or without a
terminal) and signs the user out of every session.
A profile row references its user and goes with it (cascade), and
`created_by`, `updated_by` and `user_id` take the key shape of
`Config.UserKey`: `cms.UserKeyInt` (default), `cms.UserKeyUUID` or
`cms.UserKeyULID`, as PHP derives it from the user model. Settings → Users
does the same from the admin: it lists the host's users with their access,
creates a user (who gets access at once), edits name, email and password,
and grants or revokes. Any admin edits their own row and users without
access; another admin's row and its revoke belong to the owner, and while
`Config.Roles` is on to whoever holds `cms.AbilityAdmins` too (not in
`cms.Abilities`, as PHP `CmsAbilities::ADMINS`).

`Config.IsAdmin func(ctx, userID string) (bool, error)` hands the access
decision to the host, as a PHP user model implementing `CmsAdmin`: the panel
gate, sign-in, draft preview, the API and the bell's recipients ask it
instead of the profile rows. Users then shows "Managed by application" on
every row and refuses grant and revoke, `cms:admin:*` warn that the profile
row does not decide, and the profile page creates a profile row on its first
save (the owner keeps theirs from `cms:admin:create`).

Settings → Languages adds a language from a catalog of 33 locales (the
native name and og:locale come with it), edits, trashes, restores and
deletes it, with PHP `LanguageObserver`'s rules: the default is active
everywhere and is never deleted or unset, and a language off in the admin
is off on the site. The panel's content locales follow it on every request,
as PHP `SyncContentLocales`: the cms sets `Panel.ContentLocalesFor` (unless
the host set its own) to the admin-active languages, the default language
the default (else the first of them). A language turned on in the admin
gets its fields in every editor, MCP included, without a restart; turned
off, its fields go and a save keeps its stored translation. The host's
`Panel.ContentLocales` only applies while no language is admin-active, so a
host need not set it. Settings → Site health is `cms:doctor` as a table.
Content → SEO report audits every live page in every site language (missing
title, description, OG image or translation, duplicate titles and
descriptions, noindex) and keeps a daily snapshot in
`tbtop_seo_audit_snapshots` for its history; `cms:seo:snapshot` writes one
from cron.

`Config.Roles` turns on the section abilities, as PHP `tbtop-cms.roles`:
each cms page asks the panel's `Abilities` (or `Can`) for its section
(`cms.AbilityPages`, `AbilityDesign`, `AbilitySubmissions`,
`AbilityRedirects` (with the SEO report), `AbilitySettings` (with Site
health), `AbilityLanguages`, `AbilityUsers`, `AbilityAudit`; `cms.Abilities`
lists them all), and a
section the user may not use answers 403 and leaves the nav. The inbox in the
header and the dashboard's submissions need `AbilitySubmissions`; making a
block shared needs `AbilityDesign`. The media library page needs
`AbilityMedia`; its API reads and adds files and folders for any of
`AbilityMedia`, `AbilityPages`, `AbilitySettings` or `AbilityDesign` (the
editors' media fields) and changes or deletes them only with `AbilityMedia`,
as PHP `AuthorizeMediaApi`. An ability the panel does not define is
denied. Off (the default), every cms admin sees every section.

With `Config.Roles` on, a notification about a section reaches only the
admins who may open it, on their bell, mail and Telegram: a form submission
needs `AbilitySubmissions`, a failed backup `AbilitySettings`, and a host's
type names its own by implementing `cms.NotificationAbility`
(`Ability() string`). The extra addresses and the Telegram groups belong to no
admin and still get it. A queued job has no signed-in user, so the cms loads
each admin with `Config.UserByID` (`models.UserByID`, the function `site.MCP`
takes; a site that calls `site.MCP` need not set it). With neither, every
admin is notified and Site health warns.

Every date shown to a person is in the app timezone: `APP_TIMEZONE` (an IANA
name, as Laravel's `config('app.timezone')`, default UTC); a panel has no zone
of its own. Admin tables and pages, the submission mail and notifications, the
audit log, the dashboard's days and SEO snapshots use it, and submitted
datetimes are read in it. Stored times stay UTC. Host code outside a request
reads it with `admin.Timezone(ctx)`.

The sign-in page, and the handler of a host with its own, call `cms.SignIn`,
which does what PHP's `LoginPage` does: 5 failures a minute per email and IP (a success clears
them), and a user without access gets the wrong-password error and stays a
guest. A refusal is a validation error on `email`:

```go
func StoreLogin(r *web.Request) *web.Response {
	form, err := r.Validate[Login]() // Email, Password, Remember
	if err != nil {
		return web.Fail(err)
	}
	if err := cms.SignIn(r, form.Email, form.Password, form.Remember); err != nil {
		return web.Fail(err)
	}

	return auth.RedirectIntended("/admin")
}
```

Keep sessions in the database (`SESSION_DRIVER=database`; `go-demo` makes it
the default) so sign-out ends a copied cookie too.

A form block embeds `cms.Accepts[R]`, R being a laravel-go form (json tags,
`Rules`, optional `Authorize`). `POST /_cms/forms/{locale}/{page}/{block}`
(10 a minute) validates the submit into an R and saves it to the inbox
(Form submissions in the admin), or hands it to the block's
`Handle(sc *cms.SubmitContext, in cms.Input, r *R) error`; `Check` adds the
block's own checks, `FieldLabels(ctx, in, locale)` names the fields in the
inbox and the notifications (a validation message names them as laravel-go
does: `"phone": "телефон"` in the host's `lang/uk.json`, or
`rule.Field(&f.Phone, rule.Required).Label("phone number")`), a request field tagged
`inbox:"-"` is checked but not stored (a consent box), and `cms.Payload` is the R
of a form built at runtime. These methods are checked against R when the cms
starts: a `Handle` that takes `R` instead of `*R`, or a `Handle` on a block
without `Accepts`, is a start error naming the block and the signature it
needs. A stored submission is created through the `cms.SubmissionRow` model, so
the host hears it as `model.Created[cms.SubmissionRow]` (`laravel.Listen` runs
after the commit; the row carries `Kind`, `Locale`, `PageID`, `BlockID` and
`Payload()`).

A form that a page type's or a layout's template draws, with no block an
editor places (a service order form at the end of every service page), is a
`cms.NamedForm`: the form block adds `FormName() string`, and the template's
`ResolveFields` / `ResolveData` hands it `rc.FormProps[ServiceOrder]()`, a
`cms.FormProps{Action, HoneypotField}` posting from the page being rendered
(the wrapped page in a layout). It posts to the same route with the name in
place of the block id, runs the same rules, `Check` and `Handle`, lands in the
inbox with `block_id` = the name, and an admin's retry finds it by that name.
A form block without `FormName` is never reachable by its kind. The start
refuses a duplicate name, a name with anything but letters, digits, `-` and
`_`, `FormName` without `Accepts`, `FormName` on a `cms.Payload` form, and a
named form with editor fields: a form posted by name has no editor values, so
its `Handle`, `Check` and `FieldLabels` always get an empty `cms.Input`, and
the form behaves the same wherever it posts from. Copy an editor writes (a
heading, a consent text) goes on a block that renders the form with
`rc.FormProps[T]()` in its own `Resolve`.

The submit route takes laravel-go's request body limits: a multipart submit,
files included, is capped at 16 MiB and answers 413 above it. A host changes
them with `cms.Config.Forms.Limits`, the `web.Limits` that `Route.Limits`
takes (zero fields keep the default, `web.NoLimit` removes one):

```go
env := config.ReadEnv(config.Root())
cms.Config{Forms: cms.FormsConfig{
    Limits: web.Limits{Uploads: int64(env.Int("FORM_UPLOAD_MB", 20)) << 20},
}}
```

**Files in a form.** The inbox keeps no files, and laravel-go deletes an
upload when the response ends. A request with a `*web.Upload` field (nested
and lists included) on a block without `Handle` is a start error; the block's
`Handle` stores the file and saves its path. Use a disk of its own, not the
media library's: media is public by its link, and a form brings CVs and
passports.

```go
// Options.Configure. No Mount: no URL leads to the disk's files.
cfg.Filesystems.Disks["forms"] = config.LocalDisk{Root: "storage/app/forms"}

type JobRequest struct {
	Name string      `json:"name"`
	CV   *web.Upload `json:"cv"`
}

func (f *JobRequest) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Name, rule.Required),
		rule.Field(&f.CV, rule.Required, rule.Mimes("pdf"), rule.Max(10<<10)), // 10 MB
	)
}

func (JobForm) Handle(sc *cms.SubmitContext, _ cms.Input, f *JobRequest) error {
	row := struct {
		Name   string `json:"name"`
		CVPath string `json:"cv_path"`
	}{Name: f.Name}
	if f.CV != nil { // nil on an admin's retry: the row has the path already
		path, err := f.CV.Store(sc, storage.From(sc).Disk("forms"), "cv")
		if err != nil {
			return err
		}
		row.CVPath = path
	}
	_, err := sc.Save(row)

	return err
}
```

The path goes under a key of its own (`cv_path`, not `cv`): a retry decodes the
stored row back into the request, where `cv` is a file. Do not add `CVPath` to
the request itself, or a visitor could send one. The start cannot see inside a
`Handle`: one that only calls `sc.Save(f)` still loses the file, and so does a
`cms.Payload` form, whose fields are known only at runtime.

The manager gets the file from a host route that checks who asks and takes the
path from the row, never from the URL:

```go
r.Get("/form-files/{id}", func(r *web.Request) *web.Response {
	if ok, err := site.IsAdmin(r, auth.ID(r)); err != nil || !ok {
		return web.Abort(http.StatusNotFound)
	}
	id, err := r.PathInt("id")
	if err != nil {
		return web.Fail(err)
	}
	row, err := model.Find[cms.SubmissionRow](r, id)
	if err != nil {
		return web.Fail(err)
	}
	path, _ := row.Payload().Get("cv_path")
	name, _ := path.(string)
	if name == "" {
		return web.Abort(http.StatusNotFound)
	}

	return web.DiskDownload(storage.From(r).Disk("forms"), name, "")
})
```

With several servers or containers without a volume, make the disk a private
bucket (`config.S3Disk`). Deleting a submission in the admin leaves its file on
the disk: how long such files are kept is the host's to decide and clean up.

A saved submission goes to the team as set on Settings → Notifications (the
bot token is stored encrypted with the app key). Who gets what:

- Settings → Notifications ticks each type's channels for the site: what
  reaches every admin who has not chosen for themselves, the buyer's mail
  and the Telegram groups. A form submission rings the bell by default.
- Each admin's profile has the same grid, on the Notifications tab, for
  their own bell, the mail to their account's address and their own Telegram
  chat (linked on the Telegram tab). A type they never saved follows the
  site's ticks; a linked chat gets every staff type until they untick it.
- The extra addresses on Settings → Notifications belong to no admin (a
  shared support box, an accountant, a contractor): each gets the types
  ticked for it. An address saved as a bare string, before addresses had
  types, gets every type the site mails. The submit route queues a `cms.DeliverSubmission` job
(one attempt): it marks the submission handled, or failed with every
channel's error, and a failed one is retried from the submission's page. A
host needs a queue worker, or `QUEUE_CONNECTION=sync` to send in the request
as the go-demo does; a job that dies marks its submission failed, and the
queue's failed jobs keep the rest (the cms keeps no delivery log of its own).
The bell is Laravel's `notifications` table, as in PHP: the cms turns it on
with `admin.SQLNotifications` (`notifiable_type` is `API.TokenableType`) when
the panel has no store, and writes through the host's own store when it has
one (its `Send` gets a `cms.BellUser`). Each admin reads the notification in
their profile's language; a mail address or a chat reads the panel's default.

**Mail over SMTP.** laravel-go has the `log`, `resend`, `ses` and
`failover` mailers but no `smtp` one, so the cms registers `smtp` from
Laravel's env keys until laravel-go ships its own (a host's `smtp` in
`laravel.Options.Mailers` replaces it):

```sh
MAIL_MAILER=smtp
MAIL_HOST=smtp.gmail.com
MAIL_PORT=587             # STARTTLS when the server offers it; 465 or MAIL_SCHEME=smtps is TLS from the start
MAIL_USERNAME=shop@gmail.com
MAIL_PASSWORD=abcdefghijklmnop
MAIL_FROM_ADDRESS=shop@gmail.com
MAIL_FROM_NAME="My shop"
```

The password goes out only over TLS (or to localhost). `MAIL_EHLO_DOMAIN`
names the client in EHLO (default `localhost`).

Notifications are laravel-go's (`go.laravel.com/notification`): the cms adds
the `telegram` and `bell` channels to the mail one. A host's notification is
a `notification.Notification[cms.Recipient]`; `cms.Messages` builds its mail
and its short form (a Telegram message and the bell entry) on the channels
an admin enabled. A host lists the type in `Config.NotificationTypes` (`Key`,
`Label(ctx, locale)`, optional `DefaultChannels`) so that Settings →
Notifications offers its channels, and its own laravel-go channels in
`Config.Channels` (`{Key, Label}`, registered with `app.NotificationChannels`):

```go
func (n OrderShipped) Messages(ctx context.Context, to cms.Recipient) (notification.Messages, error) {
	return cms.Messages(n.Channels,
		mail.Message{Subject: "Order shipped", View: "shop::notifications.shipped.mail", Data: n.Order},
		cms.Short{Title: "Order shipped", View: "shop::notifications.shipped.short", Data: n.Order}), nil
}

channels, err := site.EnabledChannels(ctx, "shop.order_shipped")
staff, err := site.StaffRecipients(ctx) // every admin's bell, mail and chat, the extra addresses, the groups
err = site.Notify(ctx, "shop.order_shipped", OrderShipped{Order: p, Channels: channels}, staff...)
```

`EnabledChannels` names every channel the type reaches anyone on, and
`site.Notify` keeps each recipient's own routes: an admin's picks (nothing
about a section they may not open), an extra address's types, the site's ticks for a buyer or a group. Sending the staff
with `notification.Send` directly skips that filter.

A type that mails the buyer too implements `cms.CustomerMail`
(`MailsCustomer() bool`): its row on Settings → Notifications has a
"Mail to the buyer" tick (`cms.ChannelCustomerMail`) apart from the team's
mail, and a customer recipient gets the mail only while it is ticked (name it
in `DefaultChannels` to have it on by default).

A customer is a `cms.Recipient{Audience: cms.AudienceCustomer, Email: …}`,
and `site.AdminURL("/shop/orders/42")` is the absolute link into the panel
for an action. A `cms.Short` view renders when it is sent: queued with
`notification.Queue`, its `Data` arrives decoded from JSON (fields read,
methods do not), so send from a job of your own with `site.Notify`.
`site.Notify` sends to each recipient on its own (a failing one never stops
the others; the error joins a `*cms.SendError` each).

**Replacing a built-in notification.** A view copy changes a notification's
look and text; to change all of it (its subject, its channels, who of the
recipients gets what), a host gives its own class in `Config.Notifications`.
It takes the built-in, which carries the data, and goes out in its place,
the inbox's retry included:

```go
cms.Config{Notifications: cms.Notifications{
	FormSubmission: func(n cms.FormSubmissionNotification) notification.Notification[cms.Recipient] {
		return LeadArrived{n} // its own Messages(ctx context.Context, to cms.Recipient); an empty Messages skips a recipient
	},
}}
```

**Notification views.** The built-in notifications are laravel-go views in
the `tbtop-cms` namespace, rendered in the reader's admin language. To change
their look or text, put your copy at
`resources/views/vendor/tbtop-cms/<path>.html` (`laravel vendor:publish
tbtop-cms notifications.form-submission.mail` writes one to start from). A
copy reads the view's documented data; give it more through `ViewFuncs`:

| View | Data | Goes to |
|---|---|---|
| `notifications.form-submission.mail` | `cms.FormSubmissionPayload` | mail (HTML) |
| `notifications.form-submission.short` | `cms.FormSubmissionPayload` | Telegram, the bell (as text) |

`FormSubmissionPayload` carries `SubmissionID`, `PageID` (0 without a page),
the lead, the page name, `Fields` (key, label, value), the date and the
admin link, its text in `ReaderLocale`. Every view also gets
`{{cmsT .ReaderLocale "key" "name" value…}}`, a cms or host (lang files) string
in a locale, and `{{cmsBreaks .Value}}`, text with its new lines as `<br />`.
A host's own notification renders views the same way (`mail.Message.View`,
`cms.Short.View`), registered with `app.Views("shop", files)`. Subjects stay
the notification's text.

**Your own strings.** The texts the cms shows for a host (block labels,
field labels, `rc.T`) are laravel-go translations: write the English text
where it goes and word it per language in the application's
`lang/{locale}.json` (`laravel.Options.Translations`), beside its `tbtop-cms::`
lines. A text no file has is shown as written:

```go
func (CaseGrid) Label() string { return "Case grid" }
s.Text("title").Label("Title")             // in Form and Fields
rc.T("from :sum", "sum", price)            // in Resolve: "від 100"
site.T(ctx, locale, "New order :number", "number", n) // outside a page (a notification's Messages)
```

```json
{"Case grid": "Сітка кейсів", "Title": "Заголовок", "from :sum": "від :sum"}
```

The admin translates as it serializes a page, in the editor's language, else
the panel's `Locale`: the `Label`, `Description` and `Category` of blocks, page
types, layouts, collections, settings groups and schema types; a field's
label, helper text and placeholder; section, tab and column titles; the
labels of options written in code; field names in validation errors; the
MCP and Pages API descriptions (the API in the panel's `Locale`). Blocks group
by the `Category()` text, only its title is translated; the common
`content`, `forms`, `media`, `shop`, `navigation` and `layout` get the cms's
own titles, and the stock `Hero` and `ContactForm` their names and lines in
the editor's language. A page type's own
`Label()` wins over the cms's names for the stock types. Block props, field
values and stored strings (page names, options from a query) are never
translated, even when they equal a line. `rc.T` reads the page's language;
one without the line reads `APP_FALLBACK_LOCALE`'s. A key of your own
(`"blocks.case_grid.label"`) works too, then every language, en included,
needs its line. Plain tbtop/admin translates the same way (`ctx.Text`).

**The cms's own strings in another language.** The cms bundles en and uk
and registers them with laravel-go's translations (`app.Translations`), each
key under `tbtop-cms::`. A host changes any of them, or adds a language, in its own
`lang/{locale}.json` (`laravel.Options.Translations`), next to its other
lines; a key it leaves out reads the cms's, then `APP_FALLBACK_LOCALE`'s, then
en's:

```json
{
    "tbtop-cms::forms.submit_failed": "Nie udało się wysłać formularza.",
    "tbtop-cms::errors.4xx.heading": "Nie znaleziono strony"
}
```

The actions and states every admin page shows (Save, Delete, Cancel,
Restore, Delete permanently, Saved, All) are the admin's own words: the cms
shows `tbtop-admin::action.save` and the like, so a host words them once,
under `tbtop-admin::`, for the admin and the cms alike.

The keys are the ones in `cms/lang/en.json`, dotted. laravel-go does not know
them, so a typo is only the cms's own text on the site: catch it in a test
with `cmslang.Check(lang.Files)` (`cmslang` is
`github.com/DiVotek/tbtop-cms/go/cms/lang`), which names each `tbtop-cms::` line
that is no cms string. Plural lines (`a|b|c`) pick their form by Laravel's
rule for the language (Polish, Czech, Lithuanian… included). Code that reads
a cms string passes the context (`lang.T(ctx, locale, key)`): a host's
`NotificationType.Label(ctx, locale)` and `FieldLabels(ctx, in, locale)` get
it for that.

**Validation errors on the site.** A form submit runs in the page's language
(`lang.WithLocale` of laravel-go's `go.laravel.com/lang`), so a form's
`Rules()` answer in it. The admin package registers uk translations of
laravel-go's own messages (validation, pagination, login throttling,
password mails) with `app.Translations`; a host's `lang/{locale}.json` (`laravel.Options.Translations`)
wins over them and adds its field labels and `.Message(...)` texts by their
English text, the way laravel-go's localization guide shows:

```json
{"phone": "телефон", "The :attribute field is required.": "Вкажіть :attribute."}
```

Collections are kinds of entries that are not pages (reviews, team members):
a `cms.Collection` (`Key`, `Label`, `Fields`; optional `SingularLabel`,
`TitleField`, `RelatedField`, `ResolveEntry`) in `Config.Collections`. Their
entries are edited on Content → Collections, a tab per collection after the
built-in phones, emails and socials, which feed the site's contacts
(`cms.settings['site.contacts.*']`, the JSON-LD identity, llms.txt). A block
lists entries with `cms.CollectionPick(s, "reviews", "reviews")` (`.Single()`,
`.Max(n)`, `.Modes(...)`, chained with `.Label` and the other field setters in
any order): the editor picks all, the latest N, those related
to the page or by hand, and the site gets `[{id, ...fields}]` of the published
ones. Code reads them with `rc.Collection("reviews")`. A deleted entry goes to
the trash (`deleted_at`): the Deleted tab restores it or deletes it for good,
and a block that picked it by hand shows it again once restored.

Page types are only what the host lists in `Config.PageTypes`: the cms
registers none itself. The stock ones are a recipe, `cms.DefaultPageTypes()`
(`cms.BasicPage` "page", `cms.CategoryType` "category", `cms.ArticleType`
"article"). To change one (a field, a label, a template), embed it in your own
type with the same key and list that in its place; the embedded type keeps its
tree rules, schema types and markdown:

```go
type Page struct{ cms.BasicPage }

func (Page) Label() string { return "Page" }
func (Page) Fields(s *admin.S) []admin.Node {
	return []admin.Node{s.Text("hero_label").Translatable()}
}
func (Page) Template(*cms.PageRow) []map[string]any { return []map[string]any{{"kind": "Hero"}} }

cms.Config{PageTypes: []cms.PageType{Page{}, cms.CategoryType{}, cms.ArticleType{}}}
```

Home and the error pages are pages of the "page" type, so a site lists one
keyed "page"; without it `cms:doctor` reports them as invalid system pages.
Category and article are optional: a site with no blog leaves them out.

A page type's `SchemaTypes() []string` are the schema.org types its pages
may publish (the first by default, the editor picks another in SEO).
`Config.SchemaTypes` are every schema type the site has (PHP
`tbtop-cms.seo.schema_types`), and the cms registers none itself: start from
`cms.DefaultSchemaTypes()` (WebPage, AboutPage, ContactPage, ItemPage,
Article, NewsArticle, BlogPosting, CollectionPage), which the stock page
types list. A key listed twice fails `cms.New`; to change a stock type, list
yours in its place (`cms.ReplaceSchemaType(cms.DefaultSchemaTypes(), mine)`). A `cms.SchemaType` is `Key()` and `Build(sc cms.SchemaContext)
[]any`, the page's nodes in order; `sc` carries the page, its name,
description, image, dates, the identity as author and publisher, the resolved
`page.fields` and blocks, and `sc.BaseNode(type)`. Embed a stock type to add
to it:

```go
type FaqArticle struct{ cms.ArticleSchema }

func (a FaqArticle) Build(sc cms.SchemaContext) []any {
	return append(a.ArticleSchema.Build(sc), faqPage(sc.Fields["faq"]))
}

cms.Config{SchemaTypes: cms.ReplaceSchemaType(cms.DefaultSchemaTypes(), FaqArticle{"Article"})}
```

Optional: `Label()` for the editor's select, `OpenGraph(sc) cms.OpenGraph` for
og:type and the article times (without it og:type is website), and
`cms.SchemaTypeFields` (`SeoKey() string`, `Fields(s) []admin.Node`) for facts
an editor fills in per page, such as a SoftwareApplication's version: they show
in the SEO tab while the type is picked, are stored in `seo.<SeoKey>` (read them
in `Build` from `sc.Page.Seo()`), and the API and MCP write them as
`schema.fields`. A SeoKey the cms uses itself (`title`, `schema`…) fails
`cms.New`. A page type
listing a key no schema type registers (a typo, a type not added yet) fails
`cms.New`, where PHP only warns in doctor. go-demo's `host.ServiceSchema`
publishes a service with its price as an Offer.

A page type with `ArchiveOf() string` is an archive: other pages pick its
pages through that `cms.Pages` field (a topic through services' `topics`).
While no live page picks one, it is noindex and left out of the sitemap, so
empty tag pages do not dilute the site. The picks live in `tbtop_page_refs`,
written on every page save; `cms:page-refs:rebuild` recomputes it.

The sitemap `lastmod` and the schema `dateModified` are the page's last change
in that language: a write that changes one locale's texts moves that locale
only. A `category` also moves when what its list shows of a child changes
(name, summary, image, fields, order, a publish or a removal), not when only
the child's body does. `/sitemap.xml` gives each file the latest date in it.

`cms.PagesOf(cms.Field[cms.Pages](s, "topics"), "category/topic")` limits a
pages field's search to pages of those types (`"type"` takes any subtype).
The filter narrows the search only: a page picked before it was retyped
still saves and still reaches the site. Saving a page under a subtype that
a referencing field does not accept asks first and names those pages. A type
with `ListedInAll() bool` answering false (tags) leaves the pages list's All
tab and its base's tab for a tab of its own.

`cms.PagesMax(field, 3)` caps the pick, and `cms.PagesCreatable(field)` on a
field of one `PagesOf` type adds "+ Create" to the select: the typed name
becomes a published page of that type under the parent of the newest one
(starter blocks and slugs as any new page), or picks the page of that type
already named so. The first page of a type is made in Pages.

A page type with `Template(page *cms.PageRow) []map[string]any`
(`cms.PageTemplate`, PHP `template()`) has default blocks: a page made in the
admin or through the API starts with a copy (each block with a fresh id),
unless it inherits a category's starter blocks, and a page whose content is
null renders them.

A page type with `Source(rc, page) (source any, ok bool, err error)`
(`cms.SourceBacked`, PHP `isSourceBacked()`/`source()`) has one page per
object the host owns in its own tables (a product, a listing), keyed by
`page.SourceID` (unique per type, so syncs racing through `Ensure` end on one
page). Host code writes these pages through `site.SourcePages()`;
the admin never makes one: the create form and the type select leave the type
out, duplicate is hidden and refused, and the editor shows a Source card (the
type, the source id, the source's `String()` when it is a `fmt.Stringer`)
instead of the block tabs. The page keeps a null content and renders its
type's template; a block reads the object as `rc.Source()`, the schema as
`sc.Source`, the markdown twin as `mc.Source`. When `Source` answers ok false
(the object is gone) the site treats the page as unpublished: a redirect,
else 404.

```go
pages := site.SourcePages()
got, err := pages.Ensure(ctx, cms.EnsureSourcePage{
	Type: "listing", SourceID: id, Status: "published", // "" keeps the status
	Names: func() map[string]string { return map[string]string{"en": title} }, // on create only
	Slug: handle, ParentID: &sectionID, // on create only
})
err = pages.Move(ctx, child, nil)                          // to the top level, paths rewritten
_, err = pages.Trash(ctx, got.Page)                        // 404s, keeps its path; Ensure restores it
urls, err := pages.URLs(ctx, "listing", ids, rc.Locale()) // live pages only
err = pages.Touch(ctx, "listing", ids)                     // the objects changed: lastmod moves
```

`Ensure` creates the page when it is missing (name and title from `Names`,
slug in each of those locales, null content), takes it out of the trash and
moves its status; slug, texts, SEO, parent and layout belong to the editors
once it exists. `Find` sees a trashed page, `SourceIDs` lists the types'
pages out of the trash for a sync that retires the ones whose object is gone,
and `Children(ctx, parentID, typ)` the pages under one (`""`: any type).
`Move` puts a page under another parent (nil: the top level) with its
slugs kept and its subtree's paths rewritten; `Trash` refuses a page with
live children, so a sync retiring a parent object moves them out first.
A page the tree rules refuse, or a type that is not source-backed, is a
`*cms.SourcePageError`. `Touch` is for a write to the objects that their
pages show (a price, the stock): it moves the pages' `updated_at`, so their
sitemap `lastmod` and `dateModified` follow, in one bulk write with no model
events; send their URLs with `site.IndexNow` yourself. Every write moves the
content cache.

A type that also implements `cms.SourceSlugged` (`SlugFromSource() bool`)
gives its pages their default-language slug from the object (a product's
handle): `Ensure` writes `Slug` in the default language only and the other
languages take theirs from `Names`; the editor shows that slug read-only (the
other languages' stay editable) and its save keeps it. The host moves it with
`pages.SetSlug(ctx, page, handle)`, which leaves a 301 from the old path, and
reads a page's own segment with `pages.Slug(ctx, page, locale)`.

When an object shows on another page (a variant on its product's page),
`pages.RedirectTo(ctx, trashed, target, "variant=red")` makes the trashed
page's paths lead (301) to the target's with that query; `Ensure` restoring
the page clears them. Such a redirect follows the target when it moves, in
one hop with its query, and a redirect that would lead a path to itself with
a query goes.

`site.PageChecks(ctx, ids)` gives the pages' SEO checklists as the editor
shows them (without the duplicate checks, which read every page), for a
host's own list of pages; `rc.BodyHTMLOf(page)` is another page's Body as
HTML (a variant page showing its product's text).

System pages are pages the site cannot work without, found by key instead
of an id or slug: the built-in `home`, `error_4xx` and `error_5xx`, plus the
host's `Config.SystemPages` (`cms.SystemPage{Key: "search", Name: "Search",
Slug: "find", Layout: "search"}`, PHP `tbtop-cms.pages.system`). An entry
with a built-in key replaces it. `cms:install` and `cms:system-pages` create
the missing ones with their `Content` (or the type's template); the site
reads their URLs from `cms.systemPages`, a block's resolve from
`rc.SystemPageURL("search")`, the host from `site.SystemPage(ctx, key)`.
A host entry whose type is not registered or needs a parent refuses the
start, as does a duplicate key, or a `Subtype` that is not a registered
subtype of its type. An entry with `Subtype` (`{Key: "home", Subtype: "home"}`
for a home page with fields of its own) is created with it; on an existing
page whose subtype is empty, `cms:install` and `cms:system-pages` set it once
and leave one an editor chose. A package adds its own pages the way it adds
blocks: its `Into(cms.Config)` appends to `SystemPages`, skipping a key the
host already declares.

`cms:install` names the built-in pages in English (Home, Page not found,
Something went wrong). A site in another language renames them once from
its own seeder; the slugs stay:

```go
for key, name := range map[string]string{"home": "Головна", "error_4xx": "Сторінку не знайдено", "error_5xx": "Щось пішло не так"} {
	if page, err := site.SystemPage(ctx, key); err == nil && page != nil {
		_, err = site.Pages().Update(ctx, page.ID, map[string]any{
			"translations": map[string]any{"uk": map[string]any{"name": name}},
		})
	}
}
```

Setup and upkeep commands: `cms:install` (runs `migrate --force` unless
`--skip-migrations`, seeds `Config.Languages`, creates the home and error
pages; a configured default goes in as non-default, with a warning, when the
database already has another default), `cms:system-pages` (the missing system pages), `cms:doctor` (health
checks, exit 1 on an error), `cms:features` (which optional features this site
has on and off and where each is switched; `--off` lists only those that are off), `cms:page-refs:rebuild`, `cms:not-found:prune` (it
keeps `seo.not_found.retention_days`, 90 by default) and `cms:audit:prune` (it
keeps `Config.AuditRetentionDays` of the audit log, 365 by default). The cms
puts both prunes on the host's scheduler daily (`Config.NoNotFoundPrune` and
`Config.NoAuditPrune` leave them off) and a
heartbeat every minute, which `cms:doctor` reads: run `schedule:run` from
cron every minute. With `CACHE_STORE=memory`, laravel-go's default, the beat
stays in the process that ran the schedule and doctor says it cannot check. Doctor also probes the media disk, the backups with
`Config.Backup` (spatie's backup:monitor checks, read without notifying: a
warning before the first archive, an error for an unreachable disk or a stale
archive), the enabled notification channels' settings, APP_URL in production and Shell block lists
the Shell no longer declares. The site counts every
404 past the redirects in the 404 log (Content → 404 log), except scanner
noise (`Config.NotFoundIgnore`) and while `seo.not_found.enabled` is off.
Redirects and the log keep a path decoded (`старий-плуг`, not `%D1%81…`):
save redirects through `SaveRedirect`, which takes either spelling, rather than
inserting encoded paths into the table. A redirect from an address with
parameters (`/index.php?route=product/product&product_id=5`) answers every
address on that path that has them all, whatever others it has (`utm_source`
goes on to the new address, the named ones do not), and goes before the page
there; of two that fit, the one with more parameters wins.

**Backups.** `Config.Backup` registers
[spatie/laravel-backup-go](https://github.com/spatie/laravel-backup-go)
with the site's defaults:

```go
cms.Config{Backup: &cms.BackupConfig{Disks: []string{"s3"}}}
```

One zip holds the database and the files of the local media disks (a
remote media disk keeps its own copies). The scheduler runs `backup:clean`
at 01:00, `backup:run` at 01:30 (`BackupConfig.At`) and `backup:monitor` at
03:30; a failed backup, cleanup or health check reaches the staff as
`backup.failed` (mail and bell, Settings → Notifications). spatie's other
commands (`backup:list`) and settings (`BACKUP_ARCHIVE_PASSWORD` encrypts the
zip, `BackupConfig.Configure` changes the retention and the rest) work as
its docs say. A public disk as the destination refuses the start. SQLite is
copied with SQLite's online backup and needs no binary; PostgreSQL and MySQL
need `pg_dump`/`psql` and `mysqldump`/`mysql` on the server.
`cms:restore [archive] --force` loads the newest archive (or the one named)
back over the database and the media folders; without `--force` it only
says what it would replace. Stop the site first, then run `migrate` (the backup
may be older than the code) and start it again. Tables created and files uploaded
after the backup stay. A PostgreSQL dump that fails half way changes nothing;
MySQL cannot take back what it has loaded, so make a `backup:run` before.

**Analytics.** The editor enters the IDs under Settings → Analytics (GA4
Measurement ID and Measurement Protocol secret, Meta Pixel ID and
Conversions API token, GTM container, server-side GTM URL, consent banner
texts); secrets are stored encrypted. `{{cmsAnalytics}}` first in the root
view's `<head>` writes the Consent Mode defaults, then gtag.js and the Pixel
(mode "directly") or only the GTM container (mode "GTM"). A stored form
submission is sent from the server as `generate_lead` to GA4 and Meta (or
to the server-side GTM) from the queue, and the next page gets it as
`page.flash.cmsAnalytics` with the same `event_id`, so Meta counts it once
and the browser leaves GA4 to the server. `site.Track(r, cms.AnalyticsEvent{…})`
sends the host's own events the same way; `cms.VisitorOf(r)` is what to
store with an order to track a later webhook as the same visitor. A site
that asks for consent sends nothing until the `cms_consent` cookie allows
it. `Config.Analytics` turns it `Off`, `Skip`s events or `Edit`s them.
A page opened by a secret in its address (`/booking?token=…`) names it in
`PrivateParams: []string{"token"}`: GA4 and the Pixel then get the address
and the referrer without it, from the browser and the server; a package adds
its own to the list it is given. The Pixel cannot be told another address, so on such a
page it is paused and only the site's own events reach Meta. In GTM mode
Google tags and history events get the clean address too, but a container tag
that reads the built-in Page URL variable still sees the full one. The
browser half (page views on Inertia visits, the flashed events, the
consent banner's `consent.update`) ships as `analytics.ts` in the
`tbtop-cms-analytics` skill.

**Consent.** `cms.ConsentOf(r).Allows(cms.ConsentMarketing)` (or
`cms.ConsentAnalytics`) is the one check for anything that tracks a
visitor: the choice in the `cms_consent` cookie when Settings → Analytics
asks for consent, everything when it does not, nothing before the visitor
chooses. The cms's analytics and traffic sources use it; a host's own
tracking cookie or record checks it the same way.

**Traffic sources.** The cms keeps where each visitor came from (UTM tags,
ad click ids such as gclid and fbclid, the referring site, the landing
path) in an encrypted `cms_sources` cookie and stores it with every form
submission; the submission page shows it under "Where they came from".
Without marketing consent nothing is kept and a cookie already there is
removed; a visitor who agrees keeps the page they came to, which
`consent.update` of `analytics.ts` holds in the page's memory until then and
sends to `POST /_cms/sources`. A site with a consent banner of its own turns on "ask for consent"
in Settings → Analytics and has the banner write the choice to the
`cms_consent` cookie: `analytics.marketing`, `analytics`, `marketing` or
`none`, then send `{url, referrer}` of the first page there itself. A site that wants no such cookie at all takes the middleware out:

```go
laravel.Options{Middleware: func(m *laravel.Middleware, cfg *config.Config) {
	m.Remove(sources.Track(nil, nil))
}}
```
 A host or package keeps the same arrivals with its own records
through `go/sources` (`sources.Keep(ctx, kind, id)`, `sources.Of`) and
shows them with `cms.SourcesView(kind, param)` on its admin page.

Every admin and API write (pages, redirects, languages, layouts, shared
blocks, collection entries, submissions, the 404 log, settings, profiles,
admin access) goes to the `tbtop-cms` log of the `activity_log` table, as
PHP's spatie log does: the changed fields with their before and after,
block lists summed up, page bodies and SEO named without their values,
secrets redacted. Settings → Audit log lists and filters it (ability
`tbtop-cms.audit`). The table belongs to `activitylog`, a separate package
the host can use for its own models.

A host's own records join the same log: it names their type in
`Config.AuditTypes` (`cms.AuditType`: the key, its own events, their names
per locale) and logs each change with `cms.Audit(ctx, cms.AuditEntry{Type,
ID, Event, Label, Old, New, Context})`. Like the cms's entries, it is
written only for a signed-in user (or an API token's user), in the write's
transaction; Settings → Audit log names and filters the type.

| Package | What |
|---|---|
| `cms` | registries, migrations, the site route (pages, markdown twins, robots.txt, sitemap, llms.txt), SEO |
| `cms/blocks` | the stock Hero and ContactForm blocks |
| `cms/richtext` | Lexical JSON ↔ HTML ↔ markdown, pictures by media id (`MediaIDs`, `ToHTMLWith`) |
| `cms/mdtext` | markdown escaping helpers |
| `activitylog` | spatie/laravel-activitylog for laravel-go: model events and manual entries, the cms audit log writes through it |
| `cms/lang` | the package strings, `{locale}.json` |

```bash
cd go-demo && GOTOOLCHAIN=auto go test ./...   # golden replay, site and admin tests
cd go && GOTOOLCHAIN=auto go test ./...        # unit tests
# the same go-demo tests, golden replay included, on MySQL or Postgres
CMS_TEST_DATABASE_URL=postgres://127.0.0.1:5432/cms GOTOOLCHAIN=auto go test ./tests/
CMS_TEST_DATABASE_URL=mysql://127.0.0.1:3306/cms GOTOOLCHAIN=auto go test ./tests/
```

On MySQL or Postgres the user needs `CREATE DATABASE`: laraveltest makes its
`cms_test_N` copies, and a test with a second client open at once gets
`cms_2_test_N` (`cms_3_…`). The cms needs Go 1.27.1 or later: 1.27.0's
`database/sql` can hang a query whose context ends while its rows are read.

**Listening to writes.** The cms writes its rows through laravel-go models,
so a host hears `model.Created`, `model.Updated` and `model.Deleted` of them
with `laravel.Listen` (after the commit), as a Laravel host hears eloquent
events. A publish is an `Updated[cms.PageRow]` whose `Changed("status")` moves
to `published`; a trash or a restore is one whose `Changed("deleted_at")`, of
a page or a collection entry alike (`Deleted` is a delete for good).
Models: `cms.PageRow`, `cms.SubmissionRow`, `cms.EntryRow`, `cms.LayoutRow`,
`cms.SharedBlockRow`, `cms.RedirectRow`, `cms.LanguageRow`, `cms.ProfileRow`
(admin access granted = created, revoked = deleted), and `cms.SettingRow` (one row
per key). New data in a shared block is an `Updated[cms.PageRow]` of each
page it is placed on, with only `updated_at` changed. A save that changes
nothing (the editor or the API sending a page back as it is) writes nothing
and fires none.
Bulk and derived writes fire none, as a Laravel mass update: a batch lead
status, an entries reorder, the sole-default switch of languages, slugs, page
references, slug-move redirect rewrites, counters (404 hits, a token's
last use), revisions, SEO snapshots and the audit log itself.

## Errors and tracing

The cms has no error-tracker setting: it reports through laravel-go, so the
host wires Sentry or any other tracker once, in its own `Options`
(`LogHandler` and `Errors.Report`, see laravel-go's `docs/logging.md` and
`docs/errors.md`). A failure the site reads past (a block whose `Resolve`
fails or panics, a page or media read, the content cache, a notification
that was not delivered, a setting that does not decode) goes to
`laravel.Report`: logged at the error level and passed to `Errors.Report`.
The context carries `cms.page.id`, `cms.page.type`, `cms.locale`,
`cms.block.kind` and `cms.block.id` where they apply (`log.Attrs(ctx)` in the
hook). With `OTEL_EXPORTER_OTLP_ENDPOINT` set, a site page is a `cms.page`
span and each block a `cms.block` span with the same attributes, under
laravel-go's request span.

## Site client

The site's React parts (`CmsPage`, `withCmsLayouts`, `CmsBlocks`, `CmsHead`
and the stock `Hero` and `ContactForm`) are the npm package
[`@tbtop/cms-client`](../packages/cms-client), built from
`resources/js/cms`. Its version is this module's: `go get
github.com/DiVotek/tbtop-cms/go@v0.2.0` goes with `@tbtop/cms-client@0.2.0`,
so bump both together. The host's Vite build bundles it with the host's block
components and the files `cms:blocks:types` writes; see the package README.

```sh
bun add @tbtop/cms-client @inertiajs/react @json-render/core @json-render/react react zod
```

## Admin client

The admin needs no client build of the host. The panel serves tbtop's
prebuilt admin client, and the cms adds its field clients and blocks
(`resources/js/cms/admin`) on top as a plugin, embedded in this module
(`cms.AdminPlugin()`, about 25 KB) and appended to `Panel.ClientPlugins`. The
host's Vite build is for its site only.

A host with field clients or blocks of its own adds its own plugin the same
way (see tbtop's `packages/go/README.md`, "Plugins"). A host that keeps its
own Vite build sets `admin.HostClient()` and imports
`resources/js/cms/admin/blocks` in its `app.tsx`, as before; the cms then adds
no plugin.

After a change in `resources/js/cms/admin` or a tbtop bump, rebuild the
embedded plugin and commit it: `go/bin/build-admin-client` (it builds against
the tbtop commit `go/go.mod` pins).

## Pages API

`cms.Config{API: cms.APIConfig{Enabled: true}}` mounts the token API under
`/api/cms/v1` (a port of PHP `Tbtop\Cms\Api`): `GET token`, `GET locales`,
`GET/POST pages` (list filters `parent_id`, `type`, `status`, `q` on name and
heading, `updated_since`; create takes any registered `type` where the tree
allows it), `GET/PATCH/DELETE pages/{id}` (PATCH also takes `subtype`,
`parent_id` and `is_indexable`: a move is checked as the editor checks it, re-paths
the page and its subtree, and the leaf rule turns a page moved under a category
into an article; create and PATCH take `published_at` and `unpublish_at`, a
date or date-time or null to clear, the unpublish time after the publish time
as in the editor; a new page goes after its siblings), `POST pages/{id}/publish`,
`POST pages/{id}/unpublish`, `GET media` (the library, the last added first,
`q` on the name or alt text, `page`, `per_page`; MCP `cms.media.list`) and
`GET media/{id}`, `POST media` (a file imported from a public URL
into the admin's media library, `admin.Panel.ImportMedia`),
`GET types/{type}/fields` (a pages field is kind `ref`: page ids or
`{"external_id": …}`, checked against live and draft pages, the field's
`page_types` and `max`, stored as ids; a field the API has no kind for, such
as a link, a collection pick or a host FieldType, is `json`, stored as sent),
the 404 log (`not-found`) and redirects (`GET`,
`POST redirects`, `PATCH`/`DELETE redirects/{id}` for one the token made).
`cms:api-token admin@example.com` issues a token for a CMS admin; tokens are
Sanctum rows in `personal_access_tokens`. A token acts as its user with that
user's admin rights: there are no page, action or field scopes (it is meant for
the site owner's own agent). `Config.Roles` does not reach it yet: the API and
the cms MCP tools check that the user is a CMS admin, not their section
abilities, so issue tokens only to users who may change everything the API
does. It reads and writes by default; `--read` issues
one that only reads (every non-GET route answers 403). Form submissions (visitors'
personal data) need a token issued with `--submissions` (`cms.TokenSubmissions`;
no token has it otherwise, Sanctum's `*` included): `GET forms/{form}/submissions`
(the form block's kind; `lead_status`, `page`, `per_page`), and with a write
token `DELETE submissions/{id}`; MCP `cms.submissions.list`,
`cms.submissions.delete`. Its writes go to the
audit log as the user, with `via: "api"` in the entry's properties.

A page answer's `schema` is the JSON-LD type it publishes (`type`) and, for a
schema type with `cms.SchemaTypeFields`, its facts (`fields`, stored in
`seo.<SeoKey>`); a write takes `"schema": {"type", "fields"}`, the type one
of the page type's `schema_types` (`describe` lists both). A page answer lists its blocks in order (`{id, kind, active, data}`, or
`shared` for a placed shared block; `{"shared": id}` alone places one, its kind
taken from the shared block), a category's answer its `starter_blocks` (by
child type, the `{id, kind}` a new child starts with, read-only: set in the
admin), and carries `lock_version`, the ETag
`"{lock_version}"` and `external_id`. `PUT pages/{id}/blocks` with
`{"blocks": [...]}` replaces the list: an item with the id of a block the page
holds keeps it and lays `data` over its values, an item with only `kind` adds
one (active unless `"active": false`); a required field needs a value while
the block is active. `PATCH pages/{id}/blocks/{block}` with `{data, active}`
changes one block (a translatable value locale by locale, the others stay)
and adds `changes` to the answer: each value it moved, `{path, was, now}`.
`POST pages` takes `blocks` as PUT does, in place of the type's starter
blocks. `GET blocks` describes every kind and its fields. A write
sent with `If-Match` is refused with 412 when the page moved on since (PATCH,
PUT blocks, PATCH a block, publish, unpublish, DELETE). `POST pages` with an `external_id`
that a page holds answers 200 with that page instead of making another one,
and `GET pages?external_id=` finds it. Any media value (`image`, `og_image`, a
media field of the type or a block) also takes `{"url", "alt", "name"}`: the
file is imported into the library first, as `POST media` does.

With `Config.Drafts` on, a write of a published page (PATCH, PUT blocks, PATCH
a block) goes to its draft: the answer has `"draft": true`, the edits, and a
`preview_url` that shows them. `POST pages/{id}/publish` puts the draft on the
site, checked as `check` does (names, required block values) and by the rules
of the editor's form, but only for what the draft adds; when the page itself
changed after the draft was saved, it is refused until sent with `"overwrite":
true`. `"publish": true` in the write itself does both at once, and `publish` with `"publish_at"`
(a time to come, null to cancel) has the edits go live by themselves. Reads answer with the edits laid
over the page, `?live=1` (MCP `live: true`) with what the site shows.
`external_id` is written at once, and the page and its draft share one
`lock_version`.

For an agent working on the site alone: `GET describe` (locales, page types
with their fields and allowed children, block kinds, page counts in one call;
`?blocks=Hero,faq` lists only those kinds, with their fields),
`GET pages/{id}/check` (missing names, addresses or SEO texts in a shown
locale, blocks without required values or of a kind the site lacks; `ok` is
false on any error) and `GET pages/{id}/markdown?locale=` (the page as its
markdown twin shows it, a draft too).

### From host code

`site.Pages()` runs the same page handlers in process, for a seeder, an
import or a sync job: `Create(ctx, body)`, `Update(ctx, id, body)`,
`SetBlocks(ctx, id, blocks)`, `Publish(ctx, id)`. A body is the JSON body of
the matching call above, so a write gets what an API write gets: the slug rows,
a revision, page references, the type's fields and the blocks' forms checked,
the PageRow model events and an audit entry (`via: "host"`, no user). A
refusal is a `*cms.PageWriteError` with the API's status and its messages by
input key; `external_id` makes a seeder that runs again find its pages.

```go
pages := site.Pages()
p, err := pages.Create(ctx, map[string]any{"type": "article", "parent_id": blogID,
	"external_id": "seed:hello", "translations": map[string]any{
		"en": map[string]any{"name": "Hello", "slug": "hello"}}})
if err == nil {
	_, err = pages.SetBlocks(ctx, p.ID, []any{map[string]any{"kind": "Hero",
		"data": map[string]any{"title": map[string]any{"en": "Hello"}}}})
}
if err == nil {
	_, err = pages.Publish(ctx, p.ID)
}
```

The rest of the content goes the same way, never through `db.Table`, which
skips the forms, the content cache and the audit log:
`site.Layouts().Update(ctx, "shell", values)` and `SetBlocks(ctx, layout,
area, blocks)` (Design → Layouts), `site.SaveSettings(ctx, group, values)`
(only the keys sent change), `site.Entries()` with `List`, `Create(ctx,
collection, {data, status})`, `Update`, `Delete` (to the trash) and `Restore`. Values and refusals are
the API's (`PATCH /layouts/{layout}`, `PATCH /settings/{group}`,
`/collections/{collection}/entries`: its GET answers 50 a page with `meta`,
takes `page`, `per_page`, `status` and `updated_since`, and gives each
entry's `created_at` and `updated_at`; `List` reads every page). A seeder is a laravel `Seeder` that calls
them:

```go
_, err := site.SaveSettings(ctx, "site", map[string]any{"site_name": "Acme"})
if err == nil {
	_, err = site.Layouts().Update(ctx, "shell", map[string]any{
		"copyright": map[string]any{"en": "© Acme"}})
}
if err == nil {
	_, err = site.Entries().Create(ctx, "phones", map[string]any{
		"data": map[string]any{"number": "+380 67 123 45 67"}})
}
```

### MCP for the owner's agent

`site.MCP(userByID, mcp.Config{...})` is the panel's MCP config (tbtop
`admin/mcp`) for the site owner's own agent, such as Claude Desktop. The agent
signs in with a cms API token and acts as its user. It gets one tool, `run`:
a JavaScript body that calls the cms's operations by path and runs the
handlers above, many calls in one round trip:

```js
const page = cms.pages.create({ parent_id: 10, translations: { en: { name: "Spring" } },
  blocks: [{ kind: "Hero", data: { title: { en: "Spring" } } }] });
return cms.pages.check({ id: page.id });
```

The operations: `cms.site.describe` (what the site is made of), pages
(`cms.pages.list`, `get`, `check`, `markdown`, `create`, `update`,
`setBlocks`, `updateBlock`, `publish`, `unpublish`, `trash`, `restore`), settings groups
(`cms.settings.list`, `get`, `set`: site, seo, identity, notifications, the
host's), collections (`cms.entries.*`), layouts (`cms.layouts.*`), shared
blocks (`cms.sharedBlocks.*`), redirects (`cms.redirects.*`), media
(`cms.media.list`, `import`) and form submissions (`cms.submissions.*`).
`describe(path)` in the script prints one level as TypeScript:
`describe("cms")` the namespaces, `describe("cms.pages")` a line per
operation, `describe(["cms.pages.get", "cms.pages.updateBlock"])` those
operations with their argument and answer types; a wrong name throws with
the nearest ones. `cms.site.describe({blocks: ["Hero"]})` lists only the
block kinds asked for, with their fields.
An argument naming a row is `id`, one naming what the site declares is `key`
(`cms.settings.get({key: "seo"})`, `cms.layouts.get({key: "shell"})`). The
lists take the registry's `where`, `sort`, `fields`, `limit` and `offset`
and answer `{items, more}`. `cms.pages.list` gives each page in brief (names,
URLs, block kinds, the SEO texts it lacks); `cms.pages.get` reads one whole,
in the same script:

```js
const faqs = cms.pages.list({ where: { field: "blocks", op: "contains", value: "faq" } }).items;
return faqs.filter(p => p.seo_missing.length).map(p => cms.pages.get({ id: p.id }));
```

`cms.pages.setBlocks` writes the whole block list. `cms.pages.updateBlock`
changes one block: its data is laid over the block's values, a translatable
one locale by locale, and the answer's `changes` lists each value it moved
(`{path: "data.title.uk", was, now}`). A repeater's list of rows (a FAQ's
questions) is written whole: change the row in the rows the script read and
send them all, which keeps the other rows and locales:

```js
const p = cms.pages.get({ id: 11 });
const items = p.blocks[0].data.items;
items[2].answer.uk = "…";
return cms.pages.updateBlock({ id: p.id, block: p.blocks[0].id, lock_version: p.lock_version, data: { items } }).changes;
```

A redirect leads to a published page: a migration publishes its pages
first, then saves their redirects (one to a draft is refused with the page's
id).

Each operation also answers at `POST /api/{path with slashes}` with the same token
(`POST /api/cms/pages/get`, body `{"id": 11}`): with `Config.API.Enabled`
the cms mounts that API itself (`mcp.NewAPI` with the cms's tokens), apart
from the MCP server, so a host with a second MCP server (another panel, a
public one with fewer operations) gives it its own `mcp.NewAPI` only if it
wants one, under its own `Prefix`.

Operations in `Config.API.Ops` (a package's, such as a shop's, or the
host's) are in both the API and `site.MCP`'s server; the ones in the
`mcp.Config` the host passes to `site.MCP` are that MCP server's alone, and
see the user its `WithUser` sets (an API call is signed in by the token, with
no `auth` user in the context). `cms.Audit` in an operation logs the token's
user either way, marked `via` api or mcp. `Config.API.PerMinute` counts HTTP
requests: a script counts once, and over the limit the answer is a 429. Operations are grouped as routes are; types of the
arguments and the answer come from the function, a middleware wraps each
call (in a script and on the route alike):

```go
mcp.New(panel, site.MCP(models.UserByID, mcp.Config{
	WithUser: func(ctx context.Context, u any) context.Context { return auth.WithUser(ctx, u.(*models.User)) },
	Ops: func(o *mcp.Ops) {
		o.Prefix("blog").Describe("The blog's series.").Middleware(auditLog).Group(func(o *mcp.Ops) {
			o.Prefix("series").Group(func(o *mcp.Ops) {
				o.Read("list", "List series.", listSeries)
				o.Write("publish", "Publish a series' articles in order.", publishSeries)
			})
		})
	},
}))
```

The panel's generic tools
(`search`, `query`, `execute`) only with `Config.API.PanelTools`. A write
takes `lock_version` as the HTTP API takes If-Match. A `--read` token sees and
calls only the operations that read. Audit entries carry `via: "mcp"`.
`Config.API.CodeTimeout` bounds one script (20 s).

```go
mcp.New(panel, site.MCP(models.UserByID, mcp.Config{
	WithUser: func(ctx context.Context, u any) context.Context { return auth.WithUser(ctx, u.(*models.User)) },
}))
```

The endpoint is `POST /api/admin/mcp` (the panel's prefix).

