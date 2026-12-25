package features

var analytics = Area{Title: "Analytics", Features: []Feature{
	{
		Name: "Site analytics", Why: "Page views and leads in GA4 and Meta, from the browser and the server, counted once.",
		File:    "analytics.go",
		Note:    "Read the `tbtop-cms-analytics` skill first. A page opened by a secret in its address (`?token=…`) names the parameter in `Config.Analytics.PrivateParams`.",
		Switch:  "Config.Analytics.Off",
		Handles: []string{"Config.Analytics.*", "analytics.mode", "page:cms.analytics-settings", "CMS.Track()", "Track()", "VisitorOf()"},
		Parts: []Feature{
			{
				Name: "Google Analytics 4", Why: "Page views and events in GA4.", Switch: "analytics.ga4_id",
				File:    "analytics_settings.go",
				Handles: []string{"analytics.ga4_*"},
			},
			{
				Name: "Meta Pixel and Conversions API", Why: "Leads reach Meta ads even when the browser blocks the Pixel.", Switch: "analytics.meta_pixel_id",
				File:    "analytics_settings.go",
				Handles: []string{"analytics.meta_*"},
			},
			{
				Name: "Google Tag Manager", Why: "A marketer manages the tags; the server-side container is optional.", Switch: "analytics.gtm_id",
				File:    "analytics_settings.go",
				Handles: []string{"analytics.gtm_id", "analytics.sgtm_url"},
			},
		},
	},
	{
		Name: "Consent banner", Why: "Nothing is measured with cookies until the visitor agrees.", Switch: "analytics.consent",
		File:    "consent.go",
		Handles: []string{"analytics.consent*", "ConsentOf()", "CMS.ConsentOf()"},
	},
	{
		Name: "Traffic sources", Why: "Each submission shows which campaign, ad or site its visitor came from.",
		File:    "traffic_sources.go",
		Handles: []string{"SourcesView()", "SourcesPath()"},
	},
}}
