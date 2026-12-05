package cms

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"

	"go.laravel.com/mail"
	"go.laravel.com/notification"
)

/* Notifications go through laravel-go's notification package: a type is a
notification.Notification[cms.Recipient] whose Messages builds the mail and
the short form, and the cms registers the telegram and bell channels next to
laravel-go's mail one. What the cms adds is the settings around it: a
NotificationType names a type on Settings → Notifications, where an admin
picks its channels (notifications.{type}.channels, else the type's default),
and StaffRecipients are the team it reaches. A host sends its own as
laravel-go does:

	channels, err := site.EnabledChannels(ctx, "shop.order_placed")
	staff, err := site.StaffRecipients(ctx)
	err = site.Notify(ctx, "shop.order_placed", OrderPlaced{Order: p, Channels: channels}, staff...)

	func (n OrderPlaced) Messages(to cms.Recipient) (notification.Messages, error) {
		return cms.Messages(n.Channels,
			mail.Message{Subject: …, View: "shop::notifications.order.mail", Data: n.Order},
			cms.Short{Title: …, View: "shop::notifications.order.short", Data: n.Order}), nil
	}

Not ported (as in Rust): templates edited in the admin, the merchant's own
SMTP settings (mail goes through the app's mailer), test sends and the
Telegram invite flow. */

// addNotifications registers the built-in and the host's types and channel names.
func (c *CMS) addNotifications(cfg Config) error {
	c.notificationTypes = map[string]NotificationType{}
	for _, t := range append([]NotificationType{FormSubmissionType{}}, cfg.NotificationTypes...) {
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
	c.replacements = map[string]Replacement{}
	for _, r := range cfg.Replacements {
		if _, known := c.notificationTypes[r.key]; !known {
			return fmt.Errorf("Replace names notification type [%s], which is not registered", r.key)
		}
		if _, dup := c.replacements[r.key]; dup {
			return fmt.Errorf("notification type [%s] is replaced twice", r.key)
		}
		c.replacements[r.key] = r
	}
	c.channelNames = map[string]string{}
	for _, ch := range append([]NotificationChannel{{"mail", "Email"}, {"telegram", "Telegram"}, {"bell", "Bell"}}, cfg.Channels...) {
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
// [DefaultChannels].
type NotificationType interface {
	Key() string
	Label(locale string) string
}

// DefaultChannels are a type's channels until the setting says otherwise (bell).
type DefaultChannels interface{ DefaultChannels() []string }

// NotificationChannel is a host's laravel-go notification channel
// (registered with app.NotificationChannels) as Settings → Notifications
// offers it: its name and the label an admin sees.
type NotificationChannel struct {
	Key, Label string
}

// Audience is who a notification is for.
type Audience string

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

// Replacement is a host's own notification in place of a built-in one: see [Replace].
type Replacement struct {
	key string
	// of is the built-in's type, as an error names it.
	of      string
	replace func(any) (notification.Notification[Recipient], bool)
}

// Replace swaps the notification that key sends for the host's own, in
// Config.Replacements: each send of key goes out as replace(built-in), so
// the host's Messages decide what every recipient gets (an empty Messages
// skips one). The built-in carries its data: N is its type, such as
// cms.FormSubmissionNotification.
//
//	cms.Replace(cms.FormSubmission, func(n cms.FormSubmissionNotification) notification.Notification[cms.Recipient] {
//		return LeadArrived{Payloads: n.Payloads, Channels: n.Channels}
//	})
func Replace[N notification.Notification[Recipient]](key string, replace func(N) notification.Notification[Recipient]) Replacement {
	return Replacement{key: key, of: fmt.Sprintf("%T", *new(N)), replace: func(n any) (notification.Notification[Recipient], bool) {
		built, ok := n.(N)
		if !ok {
			return nil, false
		}

		return replace(built), true
	}}
}

// SendError is a notification that failed for one recipient.
type SendError struct {
	To  Recipient
	Err error
}

func (e *SendError) Error() string { return e.Err.Error() }
func (e *SendError) Unwrap() error { return e.Err }

// Notify sends notification key, n or the host's replacement for it
// ([Replace]), to each recipient on its own with laravel-go's
// notification.Send: a failing one never stops the others. The error joins
// a *SendError per recipient that failed.
//
//	err := site.Notify(ctx, "shop.order_shipped", OrderShipped{…}, staff...)
func (c *CMS) Notify(ctx context.Context, key string, n notification.Notification[Recipient], to ...Recipient) error {
	if _, ok := c.notificationTypes[key]; !ok {
		return fmt.Errorf("tbtop-cms: unknown notification type [%s]", key)
	}
	if r, ok := c.replacements[key]; ok {
		replaced, ok := r.replace(n)
		if !ok {
			return fmt.Errorf("tbtop-cms: the replacement of notification [%s] takes a %s, not a %T", key, r.of, n)
		}
		n = replaced
	}
	var errs []error
	for _, r := range to {
		if err := notification.Send(ctx, n, r); err != nil {
			slog.ErrorContext(ctx, "notifications.delivery_failed", "type", key, "error", err)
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


// EnabledChannels are the channels typeKey goes out on.
func (c *CMS) EnabledChannels(ctx context.Context, typeKey string) ([]string, error) {
	settings, err := c.store.settingsMap(ctx)
	if err != nil {
		return nil, err
	}
	var defaults []string
	if t, ok := c.notificationTypes[typeKey]; ok {
		defaults = typeDefaultChannels(t)
	}

	return enabledChannels(typeKey, defaults, settings), nil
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
