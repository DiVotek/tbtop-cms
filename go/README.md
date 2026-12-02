# tbtop/cms for Laravel for Go

A port of `tbtop/cms` to [Laravel for Go](https://go.laravel.com) (`go.laravel.com`),
with the Go admin from `github.com/DiVotek/tbtop/packages/go`. The PHP package
stays the spec: `go-demo/tests` replays the golden fixtures of
`tests/Golden/fixtures` and must answer what PHP answered.

Needs Go 1.27 (`GOTOOLCHAIN=auto` fetches it).

```go
cms.New(cms.Config{
	Blocks: []cms.Block{
		cms.WithResolve(blocks.Hero{}),
		cms.WithResolve(blocks.ContactForm{}),
		Faq{}, // a block without Resolve: its props are its fields by kind
	},
	PageTypes: []cms.PageType{Landing{}},
	Layouts:   []cms.Layout{Promo{}},
})
```

`*cms.CMS` is a `laravel.Package`: list it in `laravel.Options.Packages`.
`Admin` adds the cms pages (pages and their editor, redirects, layouts,
shared blocks, site, SEO and settings-group pages) to a tbtop admin panel:

```go
site := cms.New(cms.Config{...})
panel := site.Admin(&admin.Panel{Prefix: "/admin", Driver: admin.SQLDriver{}, ...})

laravel.Options{Packages: []laravel.Package{site, admin.New(panel)}}
```

| Package | What |
|---|---|
| `cms` | registries, migrations, the site route (pages, markdown twins, robots.txt, sitemap, llms.txt), SEO |
| `cms/blocks` | the stock Hero and ContactForm blocks |
| `cms/richtext` | Lexical JSON ↔ HTML ↔ markdown |
| `cms/mdtext` | markdown escaping helpers |
| `cms/lang` | the package strings (synced from `resources/lang` by `bin/sync-lang`) |

```bash
cd go-demo && GOTOOLCHAIN=auto go test ./...   # golden replay, site and admin tests
cd go && GOTOOLCHAIN=auto go test ./...        # unit tests
```
