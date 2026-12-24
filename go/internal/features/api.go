package features

var api = Area{Key: "api", Title: "API, MCP and webhooks", Features: []Feature{
	{
		Name: "Pages API", Why: "Scripts and other systems read and write pages, settings and collections with a token.", Switch: "Config.API.Enabled",
		Handles: []string{"Config.API.Enabled", "Config.API.PerMinute", "Config.API.TokenableType", "cms:api-token", "CMS.IssueAPIToken()"},
	},
	{
		Name: "MCP for the owner's agent", Why: "The site owner's agent edits the site in the cms's own terms.",
		Handles: []string{"CMS.MCP()", "Config.API.CodeTimeout", "Config.API.PanelTools"},
	},
	{
		Name: "The host's own operations", Why: "An operation of the site (orders, bookings) reaches agents and the API like the cms's own.",
		Handles: []string{"Config.API.Ops"},
	},
	{
		Name: "Webhooks", Why: "Another system hears of a published page or a new submission, with a signed request. Experimental.", Switch: "Config.Webhooks",
		Handles: []string{"Config.Webhooks", "cms:webhook:add", "CMS.AddWebhook()", "NewWebhookSecret()", "SignWebhook()"},
	},
}}
