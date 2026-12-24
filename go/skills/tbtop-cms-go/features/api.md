<!-- Written by TestFeatures from go/internal/features and the code; do not edit. -->

# API, MCP and webhooks

`go doc github.com/DiVotek/tbtop-cms/go/cms <name>` has the details of a `Config` field's type, an interface or a function.

## Pages API

Scripts and other systems read and write pages, settings and collections with a token.

**Off** until the host sets `Config.API.Enabled`.

- `CMS.IssueAPIToken()`: IssueAPIToken issues a token named name for the host user userID with access; it returns the bearer, shown once
- `Config.API.Enabled`: Enabled mounts the routes; off by default
- `Config.API.PerMinute`: PerMinute is the requests a token's user may make a minute (60); a negative value turns the limit off
- `Config.API.TokenableType`: TokenableType is personal_access_tokens.tokenable_type of the host's users
- `cms:api-token`: Issue an API token for a CMS admin

## MCP for the owner's agent

The site owner's agent edits the site in the cms's own terms.

- `CMS.MCP()`: MCP is the panel's MCP config for the site owner's agent
- `Config.API.CodeTimeout`: CodeTimeout bounds one script of the MCP run tool (20 s when zero)
- `Config.API.PanelTools`: PanelTools also serves the admin's generic MCP tools (search, query, execute: every admin page's forms) beside the cms tools

## The host's own operations

An operation of the site (orders, bookings) reaches agents and the API like the cms's own.

- `Config.API.Ops`: Ops declare a package's operations (a shop's) beside the cms's, as the admin's mcp.Ops does

## Webhooks

Another system hears of a published page or a new submission, with a signed request. Experimental.

**Off** until the host sets `Config.Webhooks`.

- `CMS.AddWebhook()`: AddWebhook stores a webhook to url for events (nil: all); it returns its id and secret, shown once
- `Config.Webhooks`: Webhooks turns on signed event webhooks (cms:webhook:add)
- `NewWebhookSecret()`: NewWebhookSecret is a fresh whsec_ secret
- `SignWebhook()`: SignWebhook is the webhook-signature of body sent as id at ts under secret
- `cms:webhook:add`: Add a webhook
