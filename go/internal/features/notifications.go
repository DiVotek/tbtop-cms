package features

var notifications = Area{Title: "Notifications", Features: []Feature{
	{
		Name: "Mail, Telegram and the bell", Why: "The team hears of a submission or a failed backup where it wants to; each admin picks their own.",
		File:    "notifications.go",
		Note:    "A submission goes only to the bell until Mail is ticked. The cms adds the `smtp` mailer (`MAIL_*`), which laravel-go lacks.",
		Handles: []string{"notifications.*", "page:cms.notification-settings", "TelegramNotifiable", "BellNotifiable"},
	},
	{
		Name: "The host's own notification types", Why: "A new order or booking uses the same settings, channels and recipients.",
		File:    "notifications.go",
		Handles: []string{"Config.NotificationTypes", "NotificationType", "DefaultChannels", "CustomerMail", "NotificationAbility", "CMS.Notify()", "Messages()", "CMS.EnabledChannels()", "CMS.StaffRecipients()", "CMS.AdminURL()"},
	},
	{
		Name: "The host's own channels", Why: "Slack, SMS or another channel on the same settings page.",
		File:    "notifications.go",
		Handles: []string{"Config.Channels"},
	},
	{
		Name: "Replacing a built-in notification", Why: "Another subject, text or set of recipients for the cms's own notifications.",
		File:    "submission_notify.go",
		Handles: []string{"Config.Notifications.FormSubmission"},
	},
}}
