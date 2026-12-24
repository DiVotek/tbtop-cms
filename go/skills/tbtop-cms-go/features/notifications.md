<!-- Written by TestFeatures from go/internal/features and the code; do not edit. -->

# Notifications

`go doc github.com/DiVotek/tbtop-cms/go/cms <name>` has the details of any name below: read it before using one.

## Mail, Telegram and the bell

The team hears of a submission or a failed backup where it wants to; each admin picks their own.

Mail goes through laravel-go's mailer (`MAIL_MAILER`). The cms adds `smtp` (`MAIL_HOST`, `MAIL_PORT`,
`MAIL_USERNAME`, `MAIL_PASSWORD`, `MAIL_SCHEME`), which laravel-go does not have yet.

- `notifications.backup.failed.channels` (Settings → Site → Notification settings; default `[mail bell]`): Backups
- `notifications.form.submission.channels` (Settings → Site → Notification settings; default `[bell]`): New form submission
- `notifications.mail.recipients` (Settings → Site → Notification settings): Extra addresses. Addresses that are not admins: a shared support box, an accountant, a contractor. Each gets only the types ticked for it. Admins get mail at their own account address
- `notifications.telegram.bot_token` (Settings → Site → Notification settings): Bot token. Token from @BotFather. Stored encrypted; leave empty to keep the saved one
- `notifications.telegram.chat_ids` (Settings → Site → Notification settings): Chat IDs. For groups: type a chat ID and press Enter; a label after # ("-100123456789 # Managers") is kept. Everyone connects their own Telegram in their profile
- `cms.notification-settings` admin page: Notifications
- `go doc`: `BellNotifiable`, `TelegramNotifiable`

## The host's own notification types

A new order or booking uses the same settings, channels and recipients.

- `Config.NotificationTypes`: NotificationTypes are the host's notification types, after the cms's form.submission
- `go doc`: `CMS.AdminURL()`, `CMS.EnabledChannels()`, `CMS.Notify()`, `CMS.StaffRecipients()`, `CustomerMail`, `DefaultChannels`, `Messages()`, `NotificationType`

## The host's own channels

Slack, SMS or another channel on the same settings page.

- `Config.Channels`: Channels are the host's own laravel-go notification channels as Settings → Notifications offers them, after mail, telegram and bell (the host registers the channel itself with app.NotificationChannels)

## Replacing a built-in notification

Another subject, text or set of recipients for the cms's own notifications.

- `Config.Notifications.FormSubmission`: FormSubmission makes the team's notification of a submission, in place of the built-in one
