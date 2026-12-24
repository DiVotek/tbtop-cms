package features

var access = Area{Key: "access", Title: "Admin access and audit", Features: []Feature{
	{
		Name: "Admin users", Why: "Who may use the admin, from the terminal or the Users page.",
		Handles: []string{"page:cms.users", "cms:admin:*", "CMS.IsAdmin()", "CMS.GrantAdmin()", "CMS.RevokeAdmin()", "Config.UsersTable", "Config.UserKey"},
	},
	{
		Name: "Access decided by the host", Why: "An app with roles of its own says who is an admin.", Switch: "Config.IsAdmin",
		Handles: []string{"Config.IsAdmin"},
	},
	{
		Name: "Section abilities", Why: "An editor sees Pages but not Settings or Users.", Switch: "Config.Roles",
		Handles: []string{"Config.Roles"},
	},
	{
		Name: "Sign-in and profile", Why: "The admin's sign-in page and each admin's own name, language, password and notifications.",
		Handles: []string{"page:cms.login", "page:cms.profile", "SignIn()", "Config.Profile.DisablePasswordChange"},
	},
	{
		Name: "Audit log", Why: "Who changed what and when, in the admin and through the API; the host's records can join.",
		Handles: []string{"page:cms.audit*", "Audit()", "Config.AuditTypes", "Config.AuditRetentionDays", "Config.NoAuditPrune", "cms:audit:prune", "CMS.PruneAudit()"},
	},
}}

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

var operations = Area{Key: "operations", Title: "Running the site", Features: []Feature{
	{
		Name: "Backups", Why: "The database and the media files copied every day, and a command that loads them back.", Switch: "Config.Backup",
		Handles: []string{"Config.Backup*", "cms:restore"},
	},
	{
		Name: "Site health", Why: "Finds what is set up wrong: scheduler, mail, media disk, backups, system pages.",
		Handles: []string{"cms:doctor", "page:cms.site-health", "CMS.Health()"},
	},
	{
		Name: "Content cache", Why: "The site's content reads are kept between requests and dropped on every write.", Switch: "Config.Cache.Off",
		Handles: []string{"Config.Cache.*"},
	},
	{
		Name: "Security headers", Why: "Headers every site response carries; replace or drop any of them.",
		Handles: []string{"Config.SecurityHeaders"},
	},
	{
		Name: "Debug", Why: "Block errors shown on the page in development.",
		Handles: []string{"Config.Debug"},
	},
}}

var setup = Area{Key: "setup", Title: "Site setup", Features: []Feature{
	{
		Name: "Installing", Why: "Migrations, languages and the first pages in one command.",
		Handles: []string{"cms:install", "CMS.Install()", "Config.BaseURL", "Config.Component", "Config.RootKind", "Config.AdminPath"},
	},
	{
		Name: "Languages", Why: "The site's languages, added and switched in the admin without a restart.",
		Handles: []string{"Config.Languages", "page:cms.languages", "CMS.Languages()", "CMS.DefaultLocale()", "CMS.SaveLanguage()", "CMS.DeleteLanguage()", "CMS.RestoreLanguage()", "CMS.ForceDeleteLanguage()", "LocalesOf()"},
	},
	{
		Name: "Name, logo and favicon", Why: "The site's name per language, its logo and the browser tab icon.",
		Handles: []string{"site.*", "page:cms.site-settings"},
	},
	{
		Name: "The host's own settings", Why: "A settings page for values of the site itself, private or read by the frontend.",
		Handles: []string{"Config.SettingsGroups", "SettingsGroup", "Tabbed", "PublicSettings", "SettingsTabURL()", "Secret()", "CMS.Settings()", "CMS.SaveSettings()"},
	},
	{
		Name: "Translating texts", Why: "The host's and the cms's own strings in another language, or worded differently.",
		Handles: []string{"CMS.T()"},
	},
	{
		Name: "URL helpers", Why: "Slugs as Laravel makes them per language, and a check that a link is safe to print.",
		Handles: []string{"Slugify()", "SafeHref()"},
	},
	{
		Name: "Admin dashboard and client", Why: "The first page of the admin, and the cms's part of its prebuilt frontend.",
		Handles: []string{"page:cms.dashboard", "AdminPlugin()"},
	},
}}
