package features

var redirects = Area{Title: "Redirects and the 404 log", Features: []Feature{
	{
		Name: "Redirects", Why: "Old addresses keep working after a migration or a renamed page.",
		File:    "redirects.go",
		Note:    "Save with `CMS.SaveRedirect`, never an insert.",
		Handles: []string{"page:cms.redirects", "CMS.SaveRedirect()", "Config.AllowedExternalHosts"},
	},
	{
		Name: "404 log", Why: "Which missing addresses visitors ask for, to turn into redirects.", Switch: "seo.not_found.enabled",
		File:    "notfound.go",
		Handles: []string{"seo.not_found.*", "page:cms.not-found", "Config.NotFoundIgnore", "Config.NoNotFoundPrune", "cms:not-found:prune", "CMS.PruneNotFound()"},
	},
}}
