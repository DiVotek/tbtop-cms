# tbtop cms for Laravel for Go

A page and block cms for [Laravel for Go](https://go.laravel.com) with the
tbtop Go admin: languages, pages, redirects, blocks, layouts, settings, forms,
notifications, SEO, MCP and an HTTP API.

- Go module `github.com/DiVotek/tbtop-cms/go` in [`go/`](go), released as
  tags `go/vX.Y.Z` with its [CHANGELOG](go/CHANGELOG.md).
- npm [`@tbtop/cms-client`](packages/cms-client), the site's React parts, at
  the same version.
- [`go-demo/`](go-demo): the demo host and the feature tests.

```bash
go get github.com/DiVotek/tbtop-cms/go@latest
```

Start with [`go/README.md`](go/README.md) (long-form host guide) and
[`FAQ.md`](FAQ.md); the API reference is
`go doc github.com/DiVotek/tbtop-cms/go/cms`.

> **PHP.** The Laravel (PHP) package `tbtop/cms` lives in
> [DiVotek/tbtop-cms-php](https://github.com/DiVotek/tbtop-cms-php) and is
> kept for projects already on it. Its package name on Packagist is unchanged.

## Development

```bash
bun install
go/bin/check     # gofmt, tidy, vet, race tests, go-demo tests, admin bundle, cms-client
bun run test     # resources/js tests
```

See [CLAUDE.md](CLAUDE.md) for the commands and [CONTRIBUTING.md](CONTRIBUTING.md)
for how changes land.

## License

MIT. See [LICENSE.md](LICENSE.md).
