package features

var seo = Area{Title: "SEO", Features: []Feature{
	{
		Name: "Indexing switch and robots.txt", Why: "Close the whole site to search engines, or only some paths.", Switch: "seo.indexing_enabled",
		File:    "site_files.go",
		Note:    "Outside `APP_ENV=production` robots.txt closes the site whatever the switch says.",
		Handles: []string{"seo.indexing_enabled", "seo.robots_extra", "page:cms.seo-settings", "Config.SEO.RobotsDisallow"},
	},
	{
		Name: "Sitemap", Why: "Search engines find every live page, with the date it last changed in each language.",
		File:    "site_files.go",
		Handles: []string{"seo.sitemap_per_chunk", "Config.SEO.SitemapPerChunk"},
	},
	{
		Name: "IndexNow", Why: "Bing, Yandex and others hear of a changed page within a minute instead of at the next crawl.", Switch: "seo.indexnow.enabled",
		File:    "indexnow.go",
		Note:    "Production only, and only while indexing is on.",
		Handles: []string{"seo.indexnow.enabled", "Config.SEO.IndexNowEndpoint", "CMS.IndexNow()"},
	},
	{
		Name: "Title and description templates", Why: "Titles and descriptions built from a pattern, for the site or per page type.",
		File:    "seo.go",
		Handles: []string{"seo.title_template", "seo.description_template", "seo.title_separator", "seo.default_description", "seo.type_templates.*"},
	},
	{
		Name: "Descriptions written by the type", Why: "A page whose editor wrote no description gets one from its data (a product's name and price).",
		File:    "pagetype.go",
		Note:    "When the data changes and the page row does not (a price, stock), tell the search engines yourself: `SourcePages().Touch` for the sitemap's date, `CMS.IndexNow` for the URL.",
		Handles: []string{"SeoDescribed"},
	},
	{
		Name: "Social sharing card", Why: "The picture and card type a shared link shows when the page has no picture of its own.",
		File:    "seo.go",
		Handles: []string{"seo.default_og_image", "seo.twitter_card"},
	},
	{
		Name: "Generated social images", Why: "Every page without a social image gets one drawn from a template with its title, logo and cover.", Switch: "seo.og.generate",
		File:    "og.go",
		Note:    "A template's `Data` must return all the image shows: it is hashed into the URL.",
		Handles: []string{"seo.og.*", "Config.OGImage.*", "OGImaged", "DefaultOGTemplate()"},
	},
	{
		Name: "Structured data", Why: "schema.org JSON-LD per page type and block, for rich results.",
		File:    "schema_types.go",
		Note:    "Facts only the JSON-LD needs per page go in `SchemaTypeFields`, not in page type fields.",
		Handles: []string{"Config.SchemaTypes", "SchemaType", "DefaultSchemaTypes()", "ReplaceSchemaType()", "SchemaTyped", "SchemaTypeFields", "SchemaOpenGraph", "SchemaBlock"},
	},
	{
		Name: "Identity", Why: "Who runs the site (a person, an organisation, a local business), for the JSON-LD and the site itself.", Switch: "seo.identity.type",
		File:    "admin_identity_settings.go",
		Handles: []string{"seo.identity.*", "page:cms.identity-settings"},
	},
	{
		Name: "SEO report", Why: "Every live page checked for missing titles, descriptions, images and translations, with a history of the counts.",
		File:    "seo_audit.go",
		Note:    "The host schedules `cms:seo:snapshot` itself, daily, or the history has gaps.",
		Handles: []string{"page:cms.seo-report", "cms:seo:snapshot", "CMS.SeoAudit()", "CMS.PageChecks()"},
	},
}}
