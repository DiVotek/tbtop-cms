# tbtop/cms

Minimal `tbtop` + `json-render` CMS core for Laravel. Greenfield package; the
archived `divotek/kit` is a reference only.

Composer: `tbtop/cms` · Namespace: `Tbtop\Cms`
PHP ^8.4 · Laravel 12 / 13 · No Filament.

The same repo holds the Go cms (`go/`, module `github.com/DiVotek/tbtop-cms/go`)
and its demo host (`go-demo/`): see «Go module» below. Both ship from `main`.

## Stack

- Package tools: `spatie/laravel-package-tools`
- Tests: Pest (arch + laravel plugins) on Orchestra Testbench; manual review via Workbench
- Lint: Laravel Pint (laravel preset)
- Static analysis: PHPStan / Larastan (level 6)
- Refactor: Rector
- CI: GitHub Actions — `ci.yml` runs lint, analyse, blocks-types
  (`composer types:blocks:check`), test and frontend (bun) as parallel jobs.
  A `Path filter` job gates them: PHP jobs run when PHP-side files change,
  Frontend when `resources/js` or bun config changes, the Node jobs (`Node`,
  `Node (postgres|mysql)`, `Node E2E`) when `packages/node/**` changes, everything when
  `.github/workflows` changes or on a manual run (`workflow_dispatch`);
  a docs-only change runs none, and a draft PR runs only `Workflow lint`.
  `Test (MySQL)` (`composer test:mysql`) runs only on pushes to and PRs into
  `main`. `Go` (`go/bin/check`) runs when `go/`, `go-demo/`,
  `packages/cms-client`, `resources/js/cms`, `resources/lang` or the bun
  files change. `Workflow lint` (actionlint)
  runs on workflow changes. `CI ok` sums them up and is the one required check:
  a skipped job counts as passed. A new job goes into its `needs`, and
  `bin/verify` mirrors the path filter: change both together

## Commands

```bash
composer test        # Pest
composer test:mysql  # Pest on MySQL (DB_HOST, DB_PORT, … from env)
composer lint        # Pint (fix)
composer test:lint   # Pint (check only)
composer analyse     # PHPStan
composer refactor    # Rector (apply)
composer serve       # Boot the Workbench app for manual review
bin/verify           # The gate before a push to main (see Pushing to main)
bin/release          # Commit the next version + its CHANGELOG.md section
```

`:changed` variants (`composer test:all:changed`, `lint:changed`, `analyse:changed`, …)
run the same tools against git-changed PHP files — prefer them during development.

`composer test:mysql` sets `TBTOP_TEST_DB=mysql`, which `TestCase` reads to pick
the connection (default `testing`, SQLite `:memory:`). The `DB_DATABASE`
database must exist and the user needs `CREATE DATABASE`: each parallel worker
gets its own `{DB_DATABASE}_test_N`. Those worker databases persist between
runs (the first `migrate:fresh` of each run resets them); drop them for a
clean start.

Headless checks: `vendor/bin/testbench route:list`, `vendor/bin/testbench tinker
--execute=…`, or a one-off Pest test on the existing TestCase.

Workbench quirks:

- `composer serve` needs `CACHE_STORE=array`: the seeder bumps the content-version
  cache and the database cache store has no `cache` table in the fresh sqlite.
- `composer serve` syncs `workbench/public/build` into the served `public/` at
  build time. Run `bun run build` first, or the admin 500s on a missing Vite
  manifest; if the server was already up, symlink `workbench/public/build` to
  `vendor/orchestra/testbench-core/laravel/public/build`.
- Every `composer install/update/dump-autoload` runs `package:purge-skeleton`
  (`post-autoload-dump`): the skeleton DB and `public/build` are gone and the
  admin 500s on `no such table`. Rebuild with `bun run build` and
  `CACHE_STORE=array composer build`, then restart `serve`. App log:
  `vendor/orchestra/testbench-core/laravel/storage/logs/laravel.log`.
- DB: `vendor/orchestra/testbench-core/laravel/database/database.sqlite`; every
  package table is prefixed `tbtop_`. Log in via `/_workbench/login/1`
  (seeded admin@admin.com / password). `AutoLoginAdmin` overrides
  `/_workbench/login/{id}` for any other id: to act as another user, rename
  admin@admin.com in the DB first. The seeded admin is not the owner.
- Workbench has no SSR, so JSON-LD and props are not in the HTML body: read them
  from the JSON in `<script data-page>` of the GET response.
- The tbtop demo app often holds the usual ports. Check
  `lsof -iTCP:<port>` and pass another `--port` rather than stopping a server
  you did not start.

## Testing policy

- Boundary / integration tests by default: drive the package through its public
  surface (service provider, routes, commands, models) with real wiring.
- Unit tests only for dense logic, security-sensitive code, or rules hard to
  reach from the boundary.
- Test behavior and outcomes, not private implementation shape. A
  behavior-preserving refactor must not break a test.
- Tests come with the feature and describe its behaviour.
- A fix: reproduce the bug first (with a test or by hand) and check the fix
  closes it. Commit a regression test only when the bug touches money,
  orders, permissions or the package's public API, has come back before, or
  slipped past the feature tests.
- Before adding a test, look for similar ones and what they cover: extend
  (a case in a table-driven test or a dataset), fix or replace them rather
  than add a new file. When feature tests missed a bug, fix those tests.
- Tests boot the workbench (`WithWorkbench`); its `WorkbenchServiceProvider`
  registers the Hero, ContactForm and Faq block kinds every test sees.

## Structure

```
src/        # Package code (Tbtop\Cms)
config/     # tbtop-cms.php published config
tests/      # Pest tests (boundary by default)
workbench/  # Testbench host app for manual review
docs/host/ai/  # Host-builder guide for agents; docs/ stays for package-internal notes
go/         # Go module github.com/DiVotek/tbtop-cms/go (see «Go module»)
go-demo/    # Go demo host, feature tests, golden replay
packages/cms-client/  # npm @tbtop/cms-client, the Go site's React parts
```

A new migration needs a `YYYY_MM_DD_NNNNNN_` filename in `database/migrations/`
and a `->hasMigration()` line in `CmsServiceProvider`: the migrator runs files
in filename order, and only listed files are loaded.

## Go module

The Go cms on Laravel for Go (`go.laravel.com`) and the Go admin
`github.com/DiVotek/tbtop/packages/go`. Start with `go/README.md` (long-form
host guide) and `FAQ.md`; the API reference is `go doc
github.com/DiVotek/tbtop-cms/go/cms`. The PHP package is its spec:
`go-demo/tests` replays the golden fixtures of `tests/Golden/fixtures`, so a
Go change must not change what PHP answered (don't edit the fixtures to make a
Go test pass). New cms features go to Go only unless asked otherwise.

```bash
go/bin/check                 # the Go gate, as CI runs it: gofmt, mod tidy, vet, race tests, demo tests, admin bundle, cms-client build
go/bin/check --no-bundle     # skip the admin bundle and cms-client builds (both need bun and network)
(cd go && GOTOOLCHAIN=auto go test ./...)        # unit tests
(cd go-demo && GOTOOLCHAIN=auto go test ./...)   # golden replay, site and admin tests
(cd go-demo && CMS_TEST_DATABASE_URL=mysql://127.0.0.1:3306/cms GOTOOLCHAIN=auto go test ./tests/)   # or postgres://
go/bin/build-admin-client    # after a change in resources/js/cms/admin or a tbtop bump; commit the bundle
go/bin/sync-lang             # after a change in resources/lang
go/bin/release v0.2.0        # go/CHANGELOG.md section + cms-client version, one commit; the Release workflow tags go/v0.2.0
```

Go 1.27.1 or later (`GOTOOLCHAIN=auto`). Without `--no-bundle`,
`go/bin/check` also needs `bun install` in the repo root first. On MySQL or
Postgres the test user needs `CREATE DATABASE`. `bin/verify` runs `go/bin/check` when the Go paths change.

- `go/cms` the package, `go/cms/blocks` the stock blocks, `go/activitylog`
  the audit log, `go/skills` the skills hosts install, `go/bin` the scripts.
  `resources/js/cms/admin` and `resources/lang` are shared with PHP and feed
  the Go build.
- A new Go migration is a `YYYY_MM_DD_NNNNNN_` name appended to
  `Migrations()` in `go/cms/migrations.go`.
- Every exported name has a doc comment (`go/cms/doc_coverage_test.go`); a
  host-facing change updates its doc comment and the part of `go/README.md`
  that covers it.
- Strings come from `resources/lang` through `go/bin/sync-lang`; keep en and
  uk together.
- Go commit subjects use the `go` scope (`feat(go): …`, `fix(go): …`):
  `go/bin/release` builds `go/CHANGELOG.md` from the commits touching the Go
  paths, `bin/release` leaves commits that touch only Go paths out of the
  PHP `CHANGELOG.md`.
- Admin chrome, fields and forms are tbtop's Go admin, pinned in `go/go.mod`;
  `go/bin/release` refuses a DiVotek module pinned to a commit.
- The `go` branch is an old alias of `main`, kept until it is deleted: work
  on `main`; a stray push to `go` is merged into `main`.

## tbtop/admin

The admin chrome (header, notifications, tabs, fields, slide-overs) and the PHP
DSL (`S`, `Page`, `Column`, actions) are not in this repo. They come from the
monorepo https://github.com/DiVotek/tbtop: `packages/php` is composer
`tbtop/admin`, `packages/client` is npm `@tbtop/inertia-admin`. Admin UI bugs
are fixed there — check its open PRs for the same fix first.

Read the installed version in vendor: its agent guide is
`vendor/tbtop/admin/docs/ai/`, its PHP source
`vendor/tbtop/admin/packages/php/src` (there is no `vendor/tbtop/admin/src`).

Bump `tbtop/admin` in `composer.json` and `@tbtop/inertia-admin` in
`package.json` together. `bun.lock` is committed, `composer.lock` is not.
`bun update` rewrites the `package.json` range, so set the range by hand.

## Pushing to main

The repo is trunk-based: every change lands as small commits pushed straight to
`main`, including public API changes (agreed in the discussion first).

Slice a large change so each commit leaves `main` working: the column before
the code that reads it, new code unused or behind a config flag until the last
slice. Each subject is a conventional commit (`feat:`, `fix:`, `feat!:` …) and
is its line in CHANGELOG.md, written for a host (git-cliff, `cliff.toml`). A
breaking commit carries the host's upgrade steps in a `BREAKING CHANGE:`
footer, which the changelog prints under it.

1. Commit, `git pull --rebase origin main`, then `bin/verify` (its header
   lists what it runs and its flags). Done when it ends with `is green`, which
   stamps HEAD. On a `triage` finding, fix it and verify again. The current
   CLI (`triage local`) has no ack: for a finding you judge wrong, stamp with
   `bin/verify --no-triage` and give the reason in the commit body.
2. `git push origin HEAD:main`. The pre-push hook (`composer hooks` or `bin/vendor-cache` enables it
   once per clone) passes only the stamped commit: a rejected push means new
   commits came in, so go back to step 1. Always push through the hook
   (`--no-verify` is off-limits); when triage cannot
   run (no `triage` binary, its model provider is down),
   `bin/verify --no-triage` and say so in the commit body.

## Releases

Two version lines ship from `main`: `vX.Y.Z` for `tbtop/cms` + `@tbtop/cms`
(version in `packages/node/package.json`, `CHANGELOG.md`, `bin/release`) and
`go/vX.Y.Z` for the Go module + `@tbtop/cms-client` (version in
`packages/cms-client/package.json`, `go/CHANGELOG.md`, `go/bin/release vX.Y.Z`).
Run the scripts for the lines that ship, `bin/verify`, push, then run the
Release workflow from `main` once: it tags and publishes every line whose tag
does not exist yet (Packagist and npm for `vX`; the `go/vX` tag, the Go proxy
and npm `@tbtop/cms-client` for Go) and skips the others.

## Docs

`docs/host/ai/` is verified against `src/`. A change to a host-facing
extension point — `Block`, `PageTypeInterface`, `Channel`, a config key, a
command, a route, an Inertia prop, a `Settings` key — updates the matching
file there (and `inventory.md`) in the same commit.
