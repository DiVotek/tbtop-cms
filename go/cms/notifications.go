package cms

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"go.laravel.com/mail"
	"go.laravel.com/notification"
)

/* Notifications go through laravel-go's notification package: a type is a
notification.Notification[cms.Recipient] whose Messages builds the mail and
the short form, and the cms registers the telegram and bell channels next to
laravel-go's mail one. What the cms adds is the settings around it: a
NotificationType names a type on Settings → Notifications, where the site
ticks its channels (notifications.{type}.channels, else the type's default),
each admin picks their own in their profile (notification_prefs.go), and
StaffRecipients are the team it reaches. A host sends its own as
laravel-go does:

	channels, err := site.EnabledChannels(ctx, "shop.order_placed")
	staff, err := site.StaffRecipients(ctx)
	err = site.Notify(ctx, "shop.order_placed", OrderPlaced{Order: p, Channels: channels}, staff...)

	func (n OrderPlaced) Messages(ctx context.Context, to cms.Recipient) (notification.Messages, error) {
		return cms.Messages(n.Channels,
			mail.Message{Subject: …, View: "shop::notifications.order.mail", Data: n.Order},
			cms.Short{Title: …, View: "shop::notifications.order.short", Data: n.Order}), nil
	}

Each admin links their own Telegram chat in their profile (telegram.go).

Not built: templates edited in the admin, the merchant's own
SMTP settings (mail goes through the app's mailer). */

// addNotifications registers the built-in and the host's types and channel names.
func (c *CMS) addNotifications(cfg Config) error {
	c.notificationTypes = map[string]NotificationType{}
	builtIn := []NotificationType{FormSubmissionType{}}
	if cfg.Backup != nil {
		builtIn = append(builtIn, BackupFailedType{})
	}
	if cfg.Drafts {
		builtIn = append(builtIn, DraftPublishFailedType{})
	}
	for _, t := range append(builtIn, cfg.NotificationTypes...) {
		key := t.Key()
		if key == "" {
			return errors.New("a notification type has an empty key")
		}
		if _, dup := c.notificationTypes[key]; dup {
			return fmt.Errorf("notification type [%s] is registered twice", key)
		}
		c.notificationTypes[key] = t
		c.typeKeys = append(c.typeKeys, key)
	}
	c.channelNames = map[string]string{}
	for _, ch := range append([]NotificationChannel{{Key: "mail"}, {Key: "telegram"}, {Key: "bell"}}, cfg.Channels...) {
		if ch.Key == "" {
			return errors.New("a notification channel has an empty key")
		}
		if _, known := c.channelNames[ch.Key]; !known {
			c.channelKeys = append(c.channelKeys, ch.Key)
		}
		c.channelNames[ch.Key] = ch.Label
	}

	return nil
}

// NotificationType names a kind of notification on Settings → Notifications:
// its key (notifications.{key}.channels) and its name. Optional:
// [DefaultChannels], [CustomerMail], [NotificationAbility].
type NotificationType interface {
	Key() string
	// Label is the type's name in locale, through ctx's translations.
	Label(ctx context.Context, locale string) string
}

// DefaultChannels are a type's channels until the setting says otherwise (bell).
type DefaultChannels interface{ DefaultChannels() []string }

// ChannelCustomerMail is the buyer's mail on Settings → Notifications, ticked
// apart from the team's "mail" for a type that implements [CustomerMail].
const ChannelCustomerMail = "customer_mail"

// CustomerMail is a type that mails the customer as well as the team, such
// as a placed order: Settings → Notifications ticks the customer's mail
// ([ChannelCustomerMail]) apart from the team's, and a customer recipient
// gets the mail only while it is ticked. A type's [DefaultChannels] names it
// to have it on by default.
type CustomerMail interface{ MailsCustomer() bool }

// mailsCustomer is whether the type ticks the customer's mail apart.
func (c *CMS) mailsCustomer(typeKey string) bool {
	m, ok := c.notificationTypes[typeKey].(CustomerMail)

	return ok && m.MailsCustomer()
}

// NotificationAbility is a type about one admin section, such as a form
// submission: while Config.Roles is on, only the admins who hold the ability
// get it (bell, mail and their own Telegram) and see it in their profile. The
// extra addresses and the Telegram groups belong to no admin and still get
// it. A type without it goes to every admin.
type NotificationAbility interface{ Ability() string }

// typeAbility is the ability an admin needs to get typeKey, "" for none.
func (c *CMS) typeAbility(typeKey string) string {
	if t, ok := c.notificationTypes[typeKey].(NotificationAbility); ok {
		return t.Ability()
	}

	return ""
}

// NotificationChannel is a host's laravel-go notification channel
// (registered with app.NotificationChannels) as Settings → Notifications
// offers it: its name and the label an admin sees. An empty Label reads
// notifications.channels.{Key} in the admin's language, as the built-in
// mail, telegram and bell do; a host channel gives its Label.
type NotificationChannel struct {
	Key, Label string
}

// Audience is who a notification is for.
type Audience string

// The audiences: the person who acted on the site, or the site's staff.
const (
	AudienceCustomer Audience = "customer"
	AudienceStaff    Audience = "staff"
)

// Recipient is who gets a notification, a laravel-go notifiable with one
// route on each channel it has an address for: the mail channel reads
// Email, the telegram one ChatID, the bell Bell.
type Recipient struct {
	Audience Audience
	Locale   string
	Email    string
	// ChatID is a Telegram chat id.
	ChatID string
	// Bell is the id of the admin user whose bell gets the entry.
	Bell string
	// User is the admin whose routes these are (Bell when empty): their
	// profile picks the types and channels they get. "" for anyone else.
	User string
	// Types, when set, are the only types the recipient gets: an extra
	// address of Settings → Notifications.
	Types []string
}

// MailAddress is the mail route ("" skips mail).
func (r Recipient) MailAddress() mail.Address {
	if r.Email == "" {
		return mail.Address{}
	}

	return mail.Addr(r.Email)
}

// TelegramChat is the telegram route.
func (r Recipient) TelegramChat() string { return r.ChatID }

// BellUserID is the bell route.
func (r Recipient) BellUserID() string { return r.Bell }

// TelegramNotifiable is a notifiable the telegram channel reaches.
type TelegramNotifiable interface{ TelegramChat() string }

// BellNotifiable is a notifiable the bell reaches: an admin user's id.
type BellNotifiable interface{ BellUserID() string }

// NotificationAction is a notification's link.
type NotificationAction struct {
	Label, URL string
}

// Short is a notification's short form: a Telegram message, and the bell's
// entry. Its text is Body (Telegram HTML), or View rendered with Data when it
// is sent: a host overrides a view with its own copy
// (resources/views/vendor/<namespace>/…). Sent through a queue, Data arrives
// decoded from JSON: its fields still read, its methods do not.
type Short struct {
	// Title is the bell entry's title; its line in Body is not repeated there.
	Title  string
	Body   string
	View   string
	Data   any
	Action *NotificationAction
}

// TelegramMessage is a message the telegram channel sends.
type TelegramMessage struct{ Short }

// BellMessage is an entry the bell channel writes.
type BellMessage struct{ Short }

// Messages are a notification's messages on the channels enabled names: the
// mail (when it has a subject), and short as a Telegram message and a bell
// entry (when it has a body or a view).
func Messages(enabled []string, m mail.Message, short Short) notification.Messages {
	var out notification.Messages
	if slices.Contains(enabled, "mail") && m.Subject != "" {
		out.Mail = m
	}
	if short.Body != "" || short.View != "" {
		if slices.Contains(enabled, "telegram") {
			out.Channels = append(out.Channels, TelegramMessage{short})
		}
		if slices.Contains(enabled, "bell") {
			out.Channels = append(out.Channels, BellMessage{short})
		}
	}

	return out
}

// Notifications are the host's own classes in place of the cms's
// notifications, in Config.Notifications: each takes the built-in, which
// carries its data, and returns what goes out instead, whose Messages decide
// what every recipient gets (an empty Messages skips one). Nil keeps the
// built-in.
//
//	cms.Config{Notifications: cms.Notifications{
//		FormSubmission: func(n cms.FormSubmissionNotification) notification.Notification[cms.Recipient] {
//			return LeadArrived{n}
//		},
//	}}
type Notifications struct {
	// FormSubmission makes the team's notification of a submission, in place of the built-in one.
	FormSubmission func(FormSubmissionNotification) notification.Notification[Recipient]
}

// SendError is a notification that failed for one recipient.
type SendError struct {
	To  Recipient
	Err error
}

// Error implements error.
func (e *SendError) Error() string { return e.Err.Error() }

// Unwrap returns the underlying delivery error.
func (e *SendError) Unwrap() error { return e.Err }

// Notify sends notification key, n, to each recipient on its own with
// laravel-go's notification.Send: a failing one never stops the others. Each
// recipient keeps only the routes key goes to: an admin's own channels (none
// for a section they may not open, see [NotificationAbility]), an extra
// address's types, the site's ticks for anyone else. The error joins a
// *SendError per recipient that failed.
//
//	err := site.Notify(ctx, "shop.order_shipped", OrderShipped{…}, staff...)
func (c *CMS) Notify(ctx context.Context, key string, n notification.Notification[Recipient], to ...Recipient) error {
	if _, ok := c.notificationTypes[key]; !ok {
		return fmt.Errorf("tbtop-cms: unknown notification type [%s]", key)
	}
	to, err := c.routeRecipients(ctx, key, to)
	if err != nil {
		return err
	}
	var errs []error
	for _, r := range to {
		if err := notification.Send(ctx, n, r); err != nil {
			report(ctx, err, "sending a notification", "cms.notification", key)
			errs = append(errs, &SendError{To: r, Err: err})
		}
	}

	return errors.Join(errs...)
}

func typeDefaultChannels(t NotificationType) []string {
	if d, ok := t.(DefaultChannels); ok {
		return d.DefaultChannels()
	}

	return []string{"bell"}
}

// EnabledChannels are the channels typeKey goes out on for anyone: the
// site's ticks, every admin's own channels and mail while an extra address
// picked it. Notify then keeps each recipient's own.
func (c *CMS) EnabledChannels(ctx context.Context, typeKey string) ([]string, error) {
	settings, err := c.store.settingsMap(ctx)
	if err != nil {
		return nil, err
	}

	return c.channelsFor(ctx, typeKey, settings)
}

// enabledChannels are the notifications.{type}.channels setting, else defaults.
func enabledChannels(typeKey string, defaults []string, settings map[string]any) []string {
	stored, ok := settings["notifications."+typeKey+".channels"].([]any)
	if !ok {
		return defaults
	}
	out := []string{}
	for _, k := range stored {
		if s, ok := k.(string); ok {
			out = append(out, s)
		}
	}

	return out
}

// listSetting is a list setting: a JSON array (a tags field), or text split
// on commas, semicolons and new lines; blanks dropped.
func listSetting(value any) []string {
	var pieces []string
	switch v := value.(type) {
	case []any:
		for _, item := range v {
			if s, ok := item.(string); ok {
				pieces = append(pieces, s)
			}
		}
	case string:
		pieces = strings.FieldsFunc(v, func(r rune) bool { return r == ',' || r == ';' || r == '\n' || r == '\r' })
	}
	var out []string
	for _, p := range pieces {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}

	return out
}

// chatIDs are Telegram chat ids, each maybe labeled after # ("123 # Dima");
// a group's id is negative.
func chatIDs(value any) []string {
	var ids []string
	for _, piece := range listSetting(value) {
		id, _, _ := strings.Cut(piece, "#")
		id = strings.TrimSpace(id)
		digits := strings.TrimPrefix(id, "-")
		if digits != "" && strings.Trim(digits, "0123456789") == "" && !slices.Contains(ids, id) {
			ids = append(ids, id)
		}
	}

	return ids
}
