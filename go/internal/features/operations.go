package features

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
