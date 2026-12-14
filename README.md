# tbtop/cms for Go

The Go cms on [Laravel for Go](https://go.laravel.com) (`go.laravel.com`), with the Go admin from `github.com/DiVotek/tbtop/packages/go`: languages, pages, redirects, blocks, layouts, settings, collections, forms, notifications, media, SEO, a token API and MCP tools.

Module `github.com/DiVotek/tbtop-cms/go` in `go/`, on this branch (`go`), released as tags `go/vX.Y.Z` (latest `go/v0.1.0`). The site's React parts ship as npm `@tbtop/cms-client` at the same version.

The PHP package `tbtop/cms` lives on `main` and stays for legacy projects, compatibility and migration. It is the spec the Go port answers to: `go-demo/tests` replays its golden fixtures and must answer what PHP answered.

Needs Go 1.27.1 or later (`GOTOOLCHAIN=auto` fetches it; 1.27.0's `database/sql` can hang). Linux for hosts, macOS for development, no Windows.

## Where things live

| Path | What |
| --- | --- |
| `go/cms` | the package: registries, migrations, the site route (pages, markdown twins, robots.txt, sitemap, llms.txt), SEO, admin pages, the token API, MCP tools |
| `go/cms/blocks` | the stock Hero and ContactForm blocks |
| `go/cms/richtext`, `go/cms/mdtext` | Lexical JSON to HTML and markdown, markdown escaping |
| `go/cms/lang` | the cms strings (en, uk; `go/bin/sync-lang` syncs them from `resources/lang`) |
| `go/activitylog` | spatie activitylog for laravel-go; the audit log writes through it |
| `go/skills` | `tbtop-cms-go`, `tbtop-cms-content`, `tbtop-cms-analytics`: the skills a host installs |
| `go/bin` | `check` (the gate), `release`, `sync-lang`, `build-admin-client`, `build-og-wasm` |
| `go/README.md` | the long-form host guide |
| `go-demo` | the demo host, the feature tests and the golden replay |
| `packages/cms-client` | npm `@tbtop/cms-client`: the site's React parts, same version as the module |
| `resources/js/cms`, `resources/lang` | shared with PHP: the admin plugin source that `go/bin/build-admin-client` bundles into `go/cms/client/bundle`, and the strings `go/bin/sync-lang` copies into `go/cms/lang` |
| `FAQ.md` | answers for coding agents |
| `CLAUDE.md` (`AGENTS.md`) | the rules for working in this branch |
| `src`, `tests`, `packages/node`, `workbench`, `docs/host/ai` | the PHP package and the Node twin `@tbtop/cms`: read as the spec, not the Go module |

## Use it in a host

```bash
go get github.com/DiVotek/tbtop-cms/go@v0.1.0   # resolves the tag go/v0.1.0
laravel skills:install                            # writes the cms skills into .agents/skills
```

Bump `@tbtop/cms-client` in the host's `package.json` to the same version with every module bump.

```go
site := cms.New(cms.Config{
	Blocks:      []cms.Block{blocks.Hero{}, blocks.ContactForm{}},
	PageTypes:   cms.DefaultPageTypes(),
	SchemaTypes: cms.DefaultSchemaTypes(),
})
panel := &admin.Panel{Prefix: "/admin", Driver: admin.SQLDriver{}, Packages: []admin.Package{site}}
laravel.Run(laravel.Options{Packages: []laravel.Package{site, admin.New(panel)}})
```

Everything the site has is listed in `cms.Config`: blocks, page types, layouts, field types, settings groups, collections, system pages. A bad declaration fails the start, naming what is wrong.

## Run, test, release

```bash
(cd go-demo && GOTOOLCHAIN=auto go test ./...)  # golden replay, site and admin tests
(cd go && GOTOOLCHAIN=auto go test ./...)       # unit tests
(cd go-demo && CMS_TEST_DATABASE_URL=postgres://127.0.0.1:5432/cms GOTOOLCHAIN=auto go test ./tests/)   # or mysql://
go/bin/check                                    # gofmt, mod tidy, vet, tests, admin bundle, cms-client build
go/bin/release v0.2.0                           # changelog, commit, tag go/v0.2.0; prints the push
```

The demo in a browser: `go-demo/README.md`. CI runs `go/bin/check` in `.github/workflows/go.yml`; the tag also publishes `@tbtop/cms-client` to npm.

## Reading the API

The doc comments are the reference, and a test keeps every exported name documented:

```bash
go doc github.com/DiVotek/tbtop-cms/go/cms                  # overview
go doc github.com/DiVotek/tbtop-cms/go/cms Config           # everything a host declares
go doc github.com/DiVotek/tbtop-cms/go/cms ResolveContext   # what a Resolve reads
```

`go/cms/example_test.go` is a runnable host setup. `go/README.md` covers blocks and `Resolve`, sources, the page head and OG images, users and roles, forms, notifications, collections, page and system pages, backups, analytics, errors, the clients, the pages API and MCP. What changed per release: `go/CHANGELOG.md`.

## Security and license

To report a security vulnerability, see [SECURITY.md](SECURITY.md); please do not open a public issue. MIT, see `LICENSE.md`.
