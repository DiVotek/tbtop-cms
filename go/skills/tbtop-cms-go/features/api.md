<!-- Written by TestFeatures from go/internal/features and the code; do not edit. -->

# API, MCP and webhooks

`go doc github.com/DiVotek/tbtop-cms/go/cms <name>` has the details of any name below: read it before using one.

## Pages API

Scripts and other systems read and write pages, settings and collections with a token.

**Off** until the host sets `Config.API.Enabled`.

- `Config.API.Enabled`: Enabled mounts the routes; off by default
- `Config.API.PerMinute`: PerMinute is the requests a token's user may make a minute (60); a negative value turns the limit off
- `Config.API.TokenableType`: TokenableType is personal_access_tokens.tokenable_type of the host's users
- `cms:api-token`: Issue an API token for a CMS admin
- `go doc`: `CMS.IssueAPIToken()`

## MCP for the owner's agent

The site owner's agent edits the site in the cms's own terms.

- `Config.API.CodeTimeout`: CodeTimeout bounds one script of the MCP run tool (20 s when zero)
- `Config.API.PanelTools`: PanelTools also serves the admin's generic MCP tools (search, query, execute: every admin page's forms) beside the cms tools
- `go doc`: `CMS.MCP()`

## The host's own operations

An operation of the site (orders, bookings) reaches agents and the API like the cms's own.

- `Config.API.Ops`: Ops declare a package's operations (a shop's) beside the cms's, as the admin's mcp.Ops does

## Webhooks

Another system hears of a published page or a new submission, with a signed request. Experimental.

**Off** until the host sets `Config.Webhooks`.

- `Config.Webhooks`: Webhooks turns on signed event webhooks (cms:webhook:add)
- `cms:webhook:add`: Add a webhook
- `go doc`: `CMS.AddWebhook()`, `NewWebhookSecret()`, `SignWebhook()`
