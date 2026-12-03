# go-demo

The demo host of the Go port: the stock blocks, the shop blocks and the
golden replay tests (`go test ./...` from this folder).

The FAQ block (`host/host.go`) writes its texts as keys of the demo's own
dictionaries in `lang/lang.go` (`cms.Config.Lang`): switch your profile to
Українська and the editor, the "Add block" window and its groups follow.

## Run it in a browser

From the repo root, build the client (the tbtop admin and the cms site page)
into `go-demo/public/build`. The Go admin lives on tbtop's `go` branch, ahead
of the npm release, so point `TBTOP_CLIENT` at a checkout of it:

```bash
bun install
TBTOP_CLIENT=/path/to/tbtop/packages/client/src bun run build:go-demo
```

Then, from `go-demo/`:

```bash
export APP_ENV=local APP_DEBUG=true DATABASE_URL=sqlite:storage/demo.sqlite \
  APP_KEY=base64:$(head -c32 /dev/urandom | base64) APP_URL=http://127.0.0.1:8090
go run . migrate
go run . db:seed demo            # the PHP blog golden fixture
go run . cms:install --skip-migrations
go run . cms:admin:create admin@admin.com --password=password
go run . serve --port 8090
```

Sign in at `/admin/login`. Keep the same `APP_KEY` between runs, or the
stored secrets and sessions no longer open.
