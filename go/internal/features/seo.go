package features

var seo = Area{Key: "seo", Title: "SEO", Features: []Feature{
	{
		Name: "Indexing switch and robots.txt", Why: "Close the whole site to search engines, or only some paths.", Switch: "seo.indexing_enabled",
		Handles: []string{"seo.indexing_enabled", "seo.robots_extra", "Config.SEO.RobotsDisallow"},
	},
	{
		Name: "Sitemap", Why: "Search engines find every live page, with the date it last changed in each language.",
		Handles: []string{"seo.sitemap_per_chunk", "Config.SEO.SitemapPerChunk"},
	},
	{
		Name: "IndexNow", Why: "Bing, Yandex and others hear of a changed page within a minute instead of at the next crawl.", Switch: "seo.indexnow.enabled",
		Handles: []string{"seo.indexnow.enabled", "Config.SEO.IndexNowEndpoint", "CMS.IndexNow()"},
	},
	{
		Name: "Title and description templates", Why: "Titles and descriptions built from a pattern, for the site or per page type.",
		Handles: []string{"seo.title_template", "seo.description_template", "seo.title_separator", "seo.default_description", "seo.type_templates.*"},
	},
	{
		Name: "Descriptions written by the type", Why: "A page whose editor wrote no description gets one from its data (a product's name and price).",
		Handles: []string{"SeoDescribed"},
	},
	{
		Name: "Social sharing card", Why: "The picture and card type a shared link shows when the page has no picture of its own.",
		Handles: []string{"seo.default_og_image", "seo.twitter_card"},
	},
	{
		Name: "Generated social images", Why: "Every page without a social image gets one drawn from a template with its title, logo and cover.", Switch: "seo.og.generate",
		Handles: []string{"seo.og.*", "Config.OGImage.*", "OGImaged", "DefaultOGTemplate()"},
	},
	{
		Name: "Structured data", Why: "schema.org JSON-LD per page type and block, for rich results.",
		Handles: []string{"Config.SchemaTypes", "SchemaType", "DefaultSchemaTypes()", "ReplaceSchemaType()", "SchemaTyped", "SchemaTypeFields", "SchemaOpenGraph", "SchemaBlock"},
	},
	{
		Name: "Identity", Why: "Who runs the site (a person, an organisation, a local business), for the JSON-LD and the site itself.", Switch: "seo.identity.type",
		Handles: []string{"seo.identity.*", "page:cms.identity-settings"},
	},
	{
		Name: "Redirects", Why: "Old addresses keep working after a migration or a renamed page.",
		Handles: []string{"page:cms.redirects", "CMS.SaveRedirect()", "Config.AllowedExternalHosts"},
	},
	{
		Name: "404 log", Why: "Which missing addresses visitors ask for, to turn into redirects.", Switch: "seo.not_found.enabled",
		Handles: []string{"seo.not_found.*", "page:cms.not-found", "Config.NotFoundIgnore", "Config.NoNotFoundPrune", "cms:not-found:prune", "CMS.PruneNotFound()"},
	},
	{
		Name: "SEO report", Why: "Every live page checked for missing titles, descriptions, images and translations, with a daily history.",
		Handles: []string{"page:cms.seo-report", "cms:seo:snapshot", "CMS.SeoAudit()", "CMS.PageChecks()"},
	},
	{
		Name: "SEO settings page", Why: "Where the editor finds the settings of this area.",
		Handles: []string{"page:cms.seo-settings"},
	},
}}

var ai = Area{Key: "ai", Title: "AI readers of the site", Features: []Feature{
	{
		Name: "llms.txt", Why: "A map of the site for AI agents, at /llms.txt.", Switch: "seo.llms_txt.enabled",
		Handles: []string{"seo.llms_txt.*", "Config.SEO.LlmsSections", "LlmsSection"},
	},
	{
		Name: "Pages as markdown", Why: "An agent reads a page's text at its URL plus .md, without running the site's JavaScript.", Switch: "seo.markdown.enabled",
		Handles: []string{"seo.markdown.enabled", "MarkdownBlock", "PageTypeMarkdown", "ChildrenMarkdown()"},
	},
	{
		Name: "Content signals", Why: "Tell AI crawlers whether they may index the site, answer from it and train on it.", Switch: "seo.content_signals.enabled",
		Handles: []string{"seo.content_signals.*"},
	},
}}
