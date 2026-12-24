package features

var operations = Area{Title: "Running the site", Features: []Feature{
	{
		Name: "Backups", Why: "The database and the media files copied every day, and a command that loads them back.", Switch: "Config.Backup",
		File:    "backup.go",
		Note:    "The default disk is local: set `Disks`. The scheduler must run, and PostgreSQL and MySQL need their dump and client binaries.",
		Handles: []string{"Config.Backup*", "cms:restore"},
	},
	{
		Name: "Site health", Why: "Finds what is set up wrong: scheduler, mail, media disk, backups, system pages.",
		File:    "doctor.go",
		Handles: []string{"cms:doctor", "page:cms.site-health", "CMS.Health()"},
	},
	{
		Name: "What is on and off", Why: "Which of the optional features this site has on, and where each is switched.",
		File:    "features_command.go",
		Handles: []string{"cms:features"},
	},
	{
		Name: "Content cache", Why: "The site's content reads are kept between requests and dropped on every write.", Switch: "Config.Cache.Off",
		File:    "content_cache.go",
		Handles: []string{"Config.Cache.*"},
	},
	{
		Name: "Security headers", Why: "Headers every site response carries; replace or drop any of them.",
		File:    "cms.go",
		Handles: []string{"Config.SecurityHeaders"},
	},
	{
		Name: "Debug", Why: "Block errors shown on the page in development.",
		File:    "cms.go",
		Handles: []string{"Config.Debug"},
	},
}}
