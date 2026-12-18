# Contributing to tbtop cms (Go)

Thanks for your interest in contributing. For substantial changes (new admin
sections, schema changes, anything that changes a public API) please open a
GitHub issue first to discuss the approach.

The PHP package `tbtop/cms` lives in
[DiVotek/tbtop-cms-php](https://github.com/DiVotek/tbtop-cms-php).

## Dev setup

```bash
git clone git@github.com:DiVotek/tbtop-cms.git
cd tbtop-cms
bun install
git config core.hooksPath bin/git-hooks
```

Go 1.27.1 or later (`GOTOOLCHAIN=auto` fetches it).

## Running the checks

```bash
go/bin/check                 # the Go gate, as CI runs it
go/bin/check --no-bundle     # without the admin bundle and cms-client builds
bun run typecheck            # resources/js type check
bun run test                 # resources/js tests
```

CI (`.github/workflows/ci.yml`) runs `go/bin/check` (job `Go`) and the
frontend checks (job `Frontend`) when their files change; `CI ok` sums them up.

## Pull request guidelines

- Branch from `main`.
- Commit subjects are Conventional Commits, Go ones with the `go` scope:
  `fix(go): …`, `feat(go): …`. `go/bin/release` builds `go/CHANGELOG.md` from
  them.
- Keep PRs scoped to one concern, and add or adjust tests for any behaviour
  change (boundary tests in `go-demo/tests` by default).
- Maintainers merge with a squash, so the PR title becomes the commit subject.

### Translations

Admin strings live under `resources/lang/{en,uk}` and reach Go through
`go/bin/sync-lang` (needs the `php` CLI). Keep both locales together.
