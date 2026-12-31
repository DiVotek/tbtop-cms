# FAQ for coding agents

Short answers for agents working on the Go cms or building a host on it. Each answer names the place to read next; `go doc` of the installed version wins over this file.

## Orientation

### Where is the PHP package?

In [DiVotek/tbtop-cms-php](https://github.com/DiVotek/tbtop-cms-php) (`tbtop/cms` on Packagist), kept for projects already on it. `go-demo/tests` replays golden fixtures (`go-demo/tests/testdata/golden`) first recorded from it; Go owns them now (`UPDATE_GOLDEN=1` rewrites the cases a change alters). One folder outside `go/` feeds the Go build: `resources/js/cms/admin` (the admin plugin, bundled by `go/bin/build-admin-client`); the strings are `go/cms/lang/{en,uk}.json`. The gate is `go/bin/check` (`bin/verify` runs it before a push to `main`).

### Where is the API reference?

`go doc github.com/DiVotek/tbtop-cms/go/cms` and its names. `go/cms/example_test.go` is a runnable host. `go/README.md` is the long-form guide, `go/CHANGELOG.md` what changed per release.

### Which skill do I read for what?

`tbtop-cms-go` for wiring, blocks and types; `tbtop-cms-content` to decide between a page field, a type field, a block and a layout part; `tbtop-cms-analytics` for GA4, Meta, GTM and consent. In a host they sit in `.agents/skills` after `laravel skills:install`; never edit the installed copy.

## Blocks and pages

### How do I add a block?

A type with `Kind()` and `Form(s)`, listed in `Config.Blocks`. Its props are the form's values, unless it has a typed `Resolve(rc, in Fields) (Props, error)`, found when the cms starts. `Kind()` is stored in every page: renaming it orphans the blocks already placed. After changing props, run `cms:blocks:types` and commit the generated TS. In a host's CI, `cms:blocks:types --check` fails when the committed files are stale; this repo's CI does not run it.

### My block is missing from the page and nothing failed. Why?

One of these:

- `Resolve` returned nil or an empty list: the block is left out without a warning.
- `Resolve` returned an error or panicked: left out, logged through `laravel.Report`.
- A nil slice went out as `null` and failed the generated schema: return `[]T{}`. The browser logs the drop only in preview or debug mode.
- The method is misspelled (`Reslove`): the cms does not see it and resolves the form's fields instead.

### How do I read records in a block without one query per block?

Through a source: `cms.NewSource(func(ctx, ids) (map[id]T, error))`, then `rc.Load` or `rc.LoadMany`. Each source fetches the keys of a wave in one query. Call `Load` on the goroutine `Resolve` runs on; from a goroutine you start it returns `cms.ErrLoadOutsideResolve`.

### Which page types exist?

Only the ones in `Config.PageTypes`. Start from `cms.DefaultPageTypes()`: home and error pages are of type "page"; category and article are optional. Schema types are the same: `cms.DefaultSchemaTypes()`, the cms registers none itself.

### How do I make a page the site cannot work without (cart, search)?

A system page in `Config.SystemPages`, found by key: `rc.SystemPageURL(key)` in a resolve, `site.SystemPage(ctx, key)` in host code. `cms:install` or `cms:system-pages` creates the missing ones.

### How do I list pages that pick this page, or a page's children?

`rc.ReferencedBy`, `rc.Children`, `rc.PagesOf` and their `Links` and `Paged` forms. Only type fields are indexed, not a pages field inside a block; `cms:page-refs:rebuild` rebuilds the index.

## Forms, settings, strings

### How do I add a form?

The block embeds `cms.Accepts[R]`, R a laravel-go request. Submits go to `POST /_cms/forms/{locale}/{page}/{block}` (10 a minute) and land in the inbox, or in the block's `Handle`. A form drawn by a template, not placed by an editor, is a `cms.NamedForm`. Uploads are capped at 16 MiB; `Config.Forms.Limits` changes it. The inbox keeps no files: a request with a `*web.Upload` needs a `Handle` that stores it ("Files in a form" in `go/README.md`), else the cms does not start.

### How do I read a setting?

`rc.Setting("group.key")` in a resolve. A `Secret()` field reads nil there: use `cms.Secret(ctx, key)`.

### How do I change the cms's own strings or add the host's?

The cms's: in the host's `lang/{locale}.json`, each key under `tbtop-cms::` (`"tbtop-cms::forms.submit_failed": "…"`, keys in `go/cms/lang/en.json`); `cmslang.Check(lang.Files)` in a test catches a typo. The host's own texts: English where they go, worded in the same `lang/{locale}.json`, as `go-demo/lang/uk.json` does.

## Content from code and agents

### How do I create or change pages from code (a seeder, an import)?

`site.Pages()` runs the API's page handlers in process: `Create`, `Update`, `SetBlocks`, `Publish`. Over HTTP: `Config.API.Enabled` and a token from `cms:api-token EMAIL`. For the owner's own agent: `site.MCP(...)`, served by the panel's MCP server, signed in with a cms API token, at `POST /api/admin/mcp`.

### How do I keep old URLs working after a migration?

Redirects: the admin's Redirects page, `POST redirects` in the API, or `cms.redirects.save` in the MCP run tool.

### How do I react when a page is published or a form submitted?

`laravel.Listen` on the row models' events after commit: a publish is `model.Updated[cms.PageRow]` with `Changed("status")`, a submission `model.Created[cms.SubmissionRow]`. Bulk and derived writes fire none. The cms has no events of its own.

## Running it

### The site's frontend: where do its React parts come from?

npm `@tbtop/cms-client` at the module's version. Never import them from a cms checkout or a git dependency. The Inertia app needs `createInertiaApp({ serverHead: true, … })`, so the server's SEO head wins. The admin needs no build in the host.

### robots.txt closes the whole site. Is that a bug?

No: robots.txt disallows everything while `APP_ENV` is not `production`.

### Mail does not go out.

laravel-go has no SMTP mailer; the cms registers `smtp` from `MAIL_HOST`, `MAIL_PORT`, `MAIL_USERNAME`, `MAIL_PASSWORD`, `MAIL_SCHEME`. The password goes out only over TLS or to localhost.

### Who can sign in to the admin?

Users with a `tbtop_user_profiles` row: `cms:admin:create`, `cms:admin:grant`, `cms:admin:revoke`, `cms:admin:password`. The first admin is the owner. `Config.IsAdmin` hands the decision to the host; `Config.Roles` turns on the section abilities.

### Where do errors go?

To `laravel.Report`, with page, type, locale and block in the context. The host wires the tracker once in its `Options` (`LogHandler`, `Errors.Report`); the cms has no setting for it.

### Which times are shown?

The app timezone, `APP_TIMEZONE` (default UTC). Stored times stay UTC.

### The tests on MySQL or Postgres fail at start.

The database user needs `CREATE DATABASE`: the tests make `cms_test_N` copies.

### An admin screen misbehaves. Is the fix here?

Often not: the admin chrome, fields and forms are tbtop's Go admin (`github.com/DiVotek/tbtop/packages/go`). Check its open PRs first. Upgrade in order: admin, then cms, then what is built on the cms.
