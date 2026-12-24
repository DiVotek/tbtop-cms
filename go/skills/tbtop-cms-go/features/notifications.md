<!-- Written by TestFeatures from go/internal/features and the code; do not edit. -->

# Notifications

`go doc github.com/DiVotek/tbtop-cms/go/cms <name>` has the details of a `Config` field's type, an interface or a function.

## Mail, Telegram and the bell

The team hears of a submission or a failed backup where it wants to; each admin picks their own.

- `BellNotifiable`: BellNotifiable is a notifiable the bell reaches
- `TelegramNotifiable`: TelegramNotifiable is a notifiable the telegram channel reaches
- `notifications.backup.failed.channels` (Settings → Site → Notification settings; default `[mail bell]`): Backups
- `notifications.form.submission.channels` (Settings → Site → Notification settings; default `[bell]`): New form submission
- `notifications.mail.recipients` (Settings → Site → Notification settings): Extra addresses. Addresses that are not admins: a shared support box, an accountant, a contractor. Each gets only the types ticked for it. Admins get mail at their own account address
- `notifications.telegram.bot_token` (Settings → Site → Notification settings): Bot token. Token from @BotFather. Stored encrypted; leave empty to keep the saved one
- `notifications.telegram.chat_ids` (Settings → Site → Notification settings): Chat IDs. For groups: type a chat ID and press Enter; a label after # ("-100123456789 # Managers") is kept. Everyone connects their own Telegram in their profile
- `cms.notification-settings` admin page: Notifications

## The host's own notification types

A new order or booking uses the same settings, channels and recipients.

- `CMS.AdminURL()`: AdminURL is the absolute URL of path in the admin panel, for a link in a notification
- `CMS.EnabledChannels()`: EnabledChannels are the channels typeKey goes out on for anyone
- `CMS.Notify()`: Notify sends notification key, n, to each recipient on its own with laravel-go's notification.Send
- `CMS.StaffRecipients()`: StaffRecipients are the site's team, every route a notification may take to it
- `Config.NotificationTypes`: NotificationTypes are the host's notification types, after the cms's form.submission
- `CustomerMail`: CustomerMail is a type that mails the customer as well as the team, such as a placed order
- `DefaultChannels`: DefaultChannels are a type's channels until the setting says otherwise (bell)
- `Messages()`: Messages are a notification's messages on the channels enabled names
- `NotificationType`: NotificationType names a kind of notification on Settings → Notifications

## The host's own channels

Slack, SMS or another channel on the same settings page.

- `Config.Channels`: Channels are the host's own laravel-go notification channels as Settings → Notifications offers them, after mail, telegram and bell (the host registers the channel itself with app.NotificationChannels)

## Replacing a built-in notification

Another subject, text or set of recipients for the cms's own notifications.

- `Config.Notifications.FormSubmission`: FormSubmission makes the team's notification of a submission, in place of the built-in one
