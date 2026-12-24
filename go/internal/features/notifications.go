package features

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
