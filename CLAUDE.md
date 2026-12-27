# tbtop cms (Go)

The cms on Laravel for Go (`go.laravel.com`) with the Go admin
`github.com/DiVotek/tbtop/packages/go`. Module `github.com/DiVotek/tbtop-cms/go`
(`go/`), its demo host (`go-demo/`) and npm `@tbtop/cms-client`
(`packages/cms-client`). Start with `go/README.md` (long-form host guide) and
`FAQ.md`; the API reference is `go doc github.com/DiVotek/tbtop-cms/go/cms`.

The PHP package `tbtop/cms` lives in DiVotek/tbtop-cms-php (maintenance only).
`go-demo/tests` replays golden fixtures (`go-demo/tests/testdata/golden`),
recorded from PHP first and owned by Go now. A change that means to alter an
answer rewrites its cases with `UPDATE_GOLDEN=1 go test ./tests/` (from
`go-demo`) and the fixture diff goes in the same commit; a fixture that
changes by surprise is a bug.

## Structure

```
go/                   # the module: go/cms the package, go/cms/blocks the stock blocks,
                      # go/activitylog the audit log, go/skills the skills hosts install, go/bin the scripts
go-demo/              # demo host, feature tests (go-demo/tests), golden replay
packages/cms-client/  # npm @tbtop/cms-client, built from resources/js/cms
resources/js/cms/     # the site client and the admin plugin (resources/js/cms/admin)
bin/                  # verify, check-commits, git hooks
```

`resources/js/cms/*.generated.ts` are what Go's `cms:blocks:types` writes
(recorded from PHP first): Go tests compare its generators with them, and
`pages.generated.ts` keeps `page.layout` a loose record because the npm
package cannot import a host's `cms.generated.ts`. The `*.fixture.json` next
to them and `testing/formBlocks.generated.ts` are PHP's.

## Commands

```bash
go/bin/check                 # the Go gate, as CI runs it: gofmt, mod tidy, vet, race tests, demo tests, admin bundle, cms-client build
go/bin/check --no-bundle     # skip the admin bundle and cms-client builds (both need bun and network)
(cd go && GOTOOLCHAIN=auto go test ./...)        # unit tests
(cd go-demo && GOTOOLCHAIN=auto go test ./...)   # golden replay, site and admin tests
(cd go-demo && UPDATE_GOLDEN=1 GOTOOLCHAIN=auto go test ./tests/)   # rewrite the golden cases a change alters
(cd go-demo && CMS_TEST_DATABASE_URL=mysql://127.0.0.1:3306/cms GOTOOLCHAIN=auto go test ./tests/)   # or postgres://
go/bin/build-admin-client    # after a change in resources/js/cms/admin or a tbtop bump; commit the bundle
go/bin/release v0.2.0        # go/CHANGELOG.md section + cms-client version, one commit; the Release workflow tags go/v0.2.0
bun run typecheck && bun run test   # resources/js
bin/verify                   # the gate before a push to main (see Pushing to main)
```

Go 1.27.1 or later (`GOTOOLCHAIN=auto`). Without `--no-bundle`,
`go/bin/check` also needs `bun install` in the repo root first. On MySQL or
Postgres the test user needs `CREATE DATABASE`.

- A new Go migration is a `YYYY_MM_DD_NNNNNN_` name appended to
  `Migrations()` in `go/cms/migrations.go`.
- Every exported name has a doc comment (`go/cms/doc_coverage_test.go`); a
  host-facing change updates its doc comment and the part of `go/README.md`
  that covers it.
- A new setting, `Config` field, command, admin page, exported interface or
  function belongs to a feature in `go/internal/features` (`Why` in one
  sentence, the `File` to read, a `Note` only where an agent would go wrong
  without it), or `TestFeatures` fails. Then
  `cd go && UPDATE_FEATURES=1 go test ./cms -run TestFeatures` writes
  `go/skills/tbtop-cms-go/features.md` and the index in `SKILL.md`; commit
  them with the change. A new exported struct, func type, constant or
  variable, or a change of behaviour without a new name, is not caught:
  update the `Why` or the `Note` by hand.
- Strings live in `go/cms/lang/{en,uk}.json`; keep en and uk together.
- Commit subjects use the `go` scope (`feat(go): …`, `fix(go): …`):
  `go/bin/release` builds `go/CHANGELOG.md` from the commits touching the Go
  paths.
- Admin chrome, fields and forms are tbtop's Go admin, pinned in `go/go.mod`;
  `go/bin/release` refuses a DiVotek module pinned to a commit. Admin UI bugs
  are fixed in https://github.com/DiVotek/tbtop (check its open PRs first).
- The `go` branch is an old alias of `main`, kept until it is deleted: work
  on `main`; a stray push to `go` is merged into `main`.

## Testing policy

- Boundary / integration tests by default: drive the cms through go-demo's
  HTTP routes, admin pages and commands. Unit tests only for dense logic,
  security-sensitive code, or rules hard to reach from the boundary.
- Test behaviour and outcomes, not private implementation shape.
- A fix: reproduce the bug first (with a test or by hand) and check the fix
  closes it. Commit a regression test only when the bug touches money,
  orders, permissions or the public API, has come back before, or slipped
  past the feature tests.
- Before adding a test, look for similar ones and extend them (a case in a
  table-driven test) rather than add a new file.
- Run the tests for what you changed once, and `bin/verify` once before the
  push; again only after a fix or a rebase. No repeat runs or benchmarks,
  except for migrations and flaky bugs.

## Scope

Do what the task asks. List other bugs and ideas you come across at the end of
the report and leave them alone. Report access holes and lost money or data at
once.

## CI

`ci.yml`: a `Path filter` job gates `Go` (`go/bin/check`; `go/`, `go-demo/`,
`packages/cms-client`, `resources/js/cms`, the bun files) and
`Frontend` (typecheck and `bun test resources`). `Commit format` checks the
subjects, `Workflow lint` (actionlint) runs on workflow changes. `CI ok` sums
them up and is the one required check (a skipped job counts as passed). A new
job goes into its `needs`, and `bin/verify` mirrors the path filter: change
both together.

## Pushing to main

The repo is trunk-based: every change lands as small commits pushed straight to
`main`, including public API changes (agreed in the discussion first). Slice a
large change so each commit leaves `main` working. A breaking commit carries
the host's upgrade steps in a `BREAKING CHANGE:` footer.

1. Commit, `git pull --rebase origin main`, then `bin/verify` (its header
   lists what it runs and its flags). Done when it ends with `is green`, which
   stamps HEAD. On a `triage` finding, fix it and verify again; for a finding
   you judge wrong, stamp with `bin/verify --no-triage` and give the reason in
   the commit body.
2. `git push origin HEAD:main`. The pre-push hook
   (`git config core.hooksPath bin/git-hooks`, once per clone) passes only the
   stamped commit: a rejected push means new commits came in, so go back to
   step 1. `--no-verify` is off-limits; when triage cannot run, `bin/verify
   --no-triage` and say so in the commit body.

## Releases

`go/vX.Y.Z` ships the Go module and npm `@tbtop/cms-client` at the same
version. Run `go/bin/release vX.Y.Z`, `bin/verify`, push, then run the
Release workflow from `main`: it pushes the tag, creates the GitHub Release, starts `cms-client.yml` (npm)
and asks the Go proxy for the version.
