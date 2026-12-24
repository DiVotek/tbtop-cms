package features

var forms = Area{Key: "forms", Title: "Forms", Features: []Feature{
	{
		Name: "Form blocks", Why: "A validated form whose submissions land in the admin's inbox.",
		Handles: []string{"page:cms.submissions*", "FormHandler", "FormChecker", "FieldLabeler", "CMS.SubmissionLabels()", "LeadName()", "LeadContact()", "LeadLabel()"},
	},
	{
		Name: "Forms a template draws", Why: "A form on every page of a type (an order form), with no block for an editor to place.",
		Handles: []string{"NamedForm"},
	},
	{
		Name: "Spam honeypot", Why: "A hidden field drops bots without a captcha.",
		Handles: []string{"Config.Forms.HoneypotField"},
	},
	{
		Name: "Upload limits", Why: "Larger files than the default 16 MiB in a form.",
		Handles: []string{"Config.Forms.Limits"},
	},
	{
		Name: "Keep no submissions", Why: "A site that may not store personal data hands submissions on and keeps nothing.", Switch: "Config.Forms.Discard",
		Handles: []string{"Config.Forms.Discard"},
	},
	{
		Name: "Retry a failed delivery", Why: "A submission whose notification failed is sent again from its page or from code.",
		Handles: []string{"CMS.RetrySubmission()", "IsRetryable()"},
	},
}}

var notifications = Area{Key: "notifications", Title: "Notifications", Features: []Feature{
	{
		Name: "Mail, Telegram and the bell", Why: "The team hears of a submission or a failed backup where it wants to; each admin picks their own.",
		Handles: []string{"notifications.*", "page:cms.notification-settings", "TelegramNotifiable", "BellNotifiable"},
	},
	{
		Name: "The host's own notification types", Why: "A new order or booking uses the same settings, channels and recipients.",
		Handles: []string{"Config.NotificationTypes", "NotificationType", "DefaultChannels", "CustomerMail", "CMS.Notify()", "Messages()", "CMS.EnabledChannels()", "CMS.StaffRecipients()", "CMS.AdminURL()"},
	},
	{
		Name: "The host's own channels", Why: "Slack, SMS or another channel on the same settings page.",
		Handles: []string{"Config.Channels"},
	},
	{
		Name: "Replacing a built-in notification", Why: "Another subject, text or set of recipients for the cms's own notifications.",
		Handles: []string{"Config.Notifications.FormSubmission"},
	},
}}

var analytics = Area{Key: "analytics", Title: "Analytics", Features: []Feature{
	{
		Name: "Site analytics", Why: "Page views and leads in GA4 and Meta, from the browser and the server, counted once.",
		Switch:  "Config.Analytics.Off",
		Handles: []string{"Config.Analytics.*", "analytics.mode", "page:cms.analytics-settings", "CMS.Track()", "Track()", "VisitorOf()"},
		Parts: []Feature{
			{
				Name: "Google Analytics 4", Why: "Page views and events in GA4.", Switch: "analytics.ga4_id",
				Handles: []string{"analytics.ga4_*"},
			},
			{
				Name: "Meta Pixel and Conversions API", Why: "Leads reach Meta ads even when the browser blocks the Pixel.", Switch: "analytics.meta_pixel_id",
				Handles: []string{"analytics.meta_*"},
			},
			{
				Name: "Google Tag Manager", Why: "A marketer manages the tags; the server-side container is optional.", Switch: "analytics.gtm_id",
				Handles: []string{"analytics.gtm_id", "analytics.sgtm_url"},
			},
		},
	},
	{
		Name: "Consent banner", Why: "Nothing is measured with cookies until the visitor agrees.", Switch: "analytics.consent",
		Handles: []string{"analytics.consent*", "ConsentOf()", "CMS.ConsentOf()"},
	},
	{
		Name: "Traffic sources", Why: "Each submission shows which campaign, ad or site its visitor came from.",
		Handles: []string{"SourcesView()", "SourcesPath()"},
	},
}}
