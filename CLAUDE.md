# tbtop/cms for Go

This is the Go cms on Laravel for Go (`go.laravel.com`) and the Go admin
`github.com/DiVotek/tbtop/packages/go`. Module `github.com/DiVotek/tbtop-cms/go`
in `go/`, on this branch (`go`); tags `go/vX.Y.Z`. The site's React parts are
npm `@tbtop/cms-client` (`packages/cms-client`), same version as the module.

The PHP package `tbtop/cms` lives on `main` for legacy projects, compatibility
and migration. Here it is the spec: `go-demo/tests` replays its golden
fixtures, so a Go change must not change what PHP answered.

Start with `README.md`, then `FAQ.md`. The API reference is `go doc` of
`github.com/DiVotek/tbtop-cms/go/cms`; `go/README.md` is the long-form guide.

## Commands

```bash
go/bin/check                 # the gate, as CI runs it: gofmt, mod tidy, vet, race tests, demo tests, admin bundle, cms-client build
go/bin/check --no-bundle     # skip the bundle rebuild (needs bun and network)
(cd go && GOTOOLCHAIN=auto go test ./...)        # unit tests
(cd go-demo && GOTOOLCHAIN=auto go test ./...)   # golden replay, site and admin tests
(cd go-demo && CMS_TEST_DATABASE_URL=mysql://127.0.0.1:3306/cms GOTOOLCHAIN=auto go test ./tests/)   # or postgres://
go/bin/build-admin-client    # after a change in resources/js/cms/admin or a tbtop bump; commit the bundle
go/bin/sync-lang             # after a change in resources/lang
go/bin/release v0.2.0        # changelog section, commit, tag go/v0.2.0; prints the push
```

`go/bin/check` needs `bun install` in the repo root first. Go 1.27.1 or later
(`GOTOOLCHAIN=auto`). On MySQL or Postgres the test user needs
`CREATE DATABASE`.

## Structure

```
go/cms/          # the package (registries, migrations, site route, SEO, admin pages, API, MCP)
go/cms/blocks/   # stock Hero and ContactForm blocks
go/activitylog/  # audit log package
go/skills/       # skills hosts install with `laravel skills:install`
go/bin/          # check, release, sync-lang, build-admin-client, build-og-wasm
go-demo/         # demo host, feature tests, golden replay
packages/cms-client/  # npm @tbtop/cms-client
resources/js/cms/admin, resources/lang  # shared with PHP, feed the Go build
src/ tests/ workbench/ packages/node/ docs/host/ai/  # PHP package and Node twin: the spec, not Go code
```

## Rules

- Tests drive the cms through the demo host (`go-demo/tests`): routes, admin
  pages, commands. Unit tests for dense logic. A bug fix starts with a
  failing test. The golden fixtures are PHP's answers: don't edit them to
  make a test pass.
- A new migration is a `YYYY_MM_DD_NNNNNN_` name appended to `Migrations()`
  in `go/cms/migrations.go`; a table or column that exists is skipped.
- Every exported name has a doc comment (`go/cms/doc_coverage_test.go`
  fails otherwise); a host-facing change updates its doc comment and the
  part of `go/README.md` that covers it.
- Strings come from `resources/lang` through `go/bin/sync-lang`; keep en and
  uk together.
- The admin chrome, fields and forms are tbtop's Go admin, pinned in
  `go/go.mod`. Admin bugs are fixed there; check its open PRs first.
- Commit subjects are conventional with the `go` scope (`feat(go): …`,
  `fix(go): …`); `go/bin/release` builds `go/CHANGELOG.md` from them.
- CI is `.github/workflows/go.yml` (`go/bin/check`) on pushes and PRs to
  `go`; `ci.yml` is PHP and does not run here.
