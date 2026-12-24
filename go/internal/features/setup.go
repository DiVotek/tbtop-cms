package features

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
