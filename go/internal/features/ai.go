package features

var ai = Area{Title: "AI readers of the site", Features: []Feature{
	{
		Name: "llms.txt", Why: "A map of the site for AI agents, at /llms.txt.", Switch: "seo.llms_txt.enabled",
		File:    "site_files.go",
		Handles: []string{"seo.llms_txt.*", "Config.SEO.LlmsSections", "LlmsSection"},
	},
	{
		Name: "Pages as markdown", Why: "An agent reads a page's text at its URL plus .md, without running the site's JavaScript.", Switch: "seo.markdown.enabled",
		File:    "markdown.go",
		Handles: []string{"seo.markdown.enabled", "MarkdownBlock", "PageTypeMarkdown", "ChildrenMarkdown()"},
	},
	{
		Name: "Content signals", Why: "Tell AI crawlers whether they may index the site, answer from it and train on it.", Switch: "seo.content_signals.enabled",
		File:    "admin_seo_settings.go",
		Handles: []string{"seo.content_signals.*"},
	},
}}
