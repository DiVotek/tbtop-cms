package cms

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
)

/* Notifications: a type renders its payload per Format, a channel delivers
what it rendered to a Recipient. A port of PHP Notifications, TypeDefinition
and Channel. The cms has the mail, telegram and bell channels and the
form.submission type; a host adds its own in Config and calls Notify. Which
channels a type uses is the notifications.{type}.channels setting, else the
type's default. Not ported (as in Rust): templates edited in the admin, the
merchant's own SMTP settings (mail goes through the app's mailer), test sends
and the Telegram invite flow. */

// addNotifications registers the built-in and the host's types and channels.
func (c *CMS) addNotifications(cfg Config) error {
	c.notificationTypes, c.channels = map[string]NotificationType{}, map[string]Channel{}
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
	for _, ch := range append([]Channel{MailChannel{}, TelegramChannel{}, BellChannel{}}, cfg.Channels...) {
		key := ch.Key()
		if key == "" {
			return errors.New("a notification channel has an empty key")
		}
		if _, known := c.channels[key]; !known {
			c.channelKeys = append(c.channelKeys, key)
		}
		c.channels[key] = ch
	}

	return nil
}

// Format is the shape a channel consumes.
type Format string

const (
	// FormatHTML is a full HTML body (mail).
	FormatHTML Format = "html"
	// FormatText is plain text.
	FormatText Format = "text"
	// FormatShort is a short message (a chat, the bell).
	FormatShort Format = "short"
)

// Audience is who a notification is for.
type Audience string

const (
	AudienceCustomer Audience = "customer"
	AudienceStaff    Audience = "staff"
)

// BellPanel as Recipient.Bell puts an entry in every panel user's bell.
const BellPanel = "*"

// Recipient is who gets a notification, with only the addresses it has: a
// channel's Supports picks the recipients it can reach.
type Recipient struct {
	Audience Audience
	Locale   string
	Email    string
	// ChatID is a Telegram chat id.
	ChatID string
	// Bell is the admin user whose bell gets the entry, or BellPanel.
	Bell string
}

// address is what the delivery log calls the recipient on channel.
func (r Recipient) address(channel string) string {
	switch channel {
	case "mail":
		return r.Email
	case "telegram":
		return r.ChatID
	case "bell":
		return r.bellAddress()
	}
	for _, a := range []string{r.Email, r.ChatID, r.bellAddress()} {
		if a != "" {
			return a
		}
	}

	return ""
}

func (r Recipient) bellAddress() string {
	if r.Bell == BellPanel {
		return "panel"
	}

	return r.Bell
}

// Rendered is a rendered notification.
type Rendered struct {
	Subject string
	Body    string
	// Action is where the notification points (the bell shows it as a button).
	Action *NotificationAction
}

// NotificationAction is a notification's link.
type NotificationAction struct {
	Label, URL string
}

// NotificationType is a kind of notification: its key, its name, and how it
// renders. Optional: [NotificationGroup], [NotificationAudiences],
// [DefaultChannels].
type NotificationType interface {
	Key() string
	Label(locale string) string
	// Render is payload in format for locale; nil, nil when the type has no
	// template for it (that channel is skipped). An error is that delivery's
	// failure.
	Render(payload any, format Format, locale string) (*Rendered, error)
}

// NotificationGroup is the settings tab a type is grouped under: forms, orders… ("other").
type NotificationGroup interface{ Group() string }

// NotificationAudiences are who may get a type (staff only by default).
type NotificationAudiences interface{ Audiences() []Audience }

// DefaultChannels are a type's channels until the setting says otherwise (bell).
type DefaultChannels interface{ DefaultChannels() []string }

// Channel is a way to deliver: mail, a chat, the admin bell, a host's own.
type Channel interface {
	Key() string
	Label() string
	// Format is which of a type's renderings the channel sends.
	Format() Format
	// Supports is whether to has the address the channel needs.
	Supports(to Recipient) bool
	// Send delivers message; the error lands in the log and the caller's result.
	Send(cc *ChannelContext, message Rendered, to Recipient) error
}

// ChannelContext is what a channel may read while it sends.
type ChannelContext struct {
	context.Context
	c        *CMS
	settings map[string]any
}

// Setting is a stored setting's value.
func (cc *ChannelContext) Setting(key string) any { return cc.settings[key] }

// Secret is a secret setting, decrypted; "" when unset or unreadable.
func (cc *ChannelContext) Secret(key string) string { return secret(cc, cc.settings, key) }

// Delivery is one (recipient, channel) delivery a Notify attempted.
type Delivery struct {
	Channel   string
	Recipient string
	// Error is "" when it went out.
	Error string
	// Rendering is true when the type's template failed, not the channel.
	Rendering bool
}

func typeAudiences(t NotificationType) []Audience {
	if a, ok := t.(NotificationAudiences); ok {
		return a.Audiences()
	}

	return []Audience{AudienceStaff}
}

func typeDefaultChannels(t NotificationType) []string {
	if d, ok := t.(DefaultChannels); ok {
		return d.DefaultChannels()
	}

	return []string{"bell"}
}

func typeGroup(t NotificationType) string {
	if g, ok := t.(NotificationGroup); ok {
		return g.Group()
	}

	return "other"
}

// Notify sends notification typeKey with payload to every recipient on every
// enabled channel, logging each delivery. Synchronous by design: the result
// is exactly the deliveries this call made; a failing pair never stops the
// others.
func (c *CMS) Notify(ctx context.Context, typeKey string, payload any, recipients []Recipient) ([]Delivery, error) {
	kind, ok := c.notificationTypes[typeKey]
	if !ok {
		return nil, fmt.Errorf("tbtop-cms: unknown notification type [%s]", typeKey)
	}
	settings, err := c.store.settingsMap(ctx)
	if err != nil {
		return nil, err
	}
	cc := &ChannelContext{Context: ctx, c: c, settings: settings}
	var deliveries []Delivery
	for _, to := range recipients {
		if !slices.Contains(typeAudiences(kind), to.Audience) {
			continue
		}
		for _, key := range enabledChannels(typeKey, typeDefaultChannels(kind), settings) {
			channel, ok := c.channels[key]
			if !ok || !channel.Supports(to) {
				continue
			}
			rendered, renderErr := kind.Render(payload, channel.Format(), to.Locale)
			if renderErr == nil && rendered == nil {
				continue
			}
			d, err := c.deliver(cc, typeKey, key, channel, to, rendered, renderErr)
			if err != nil {
				return deliveries, err
			}
			deliveries = append(deliveries, d)
		}
	}

	return deliveries, nil
}

// deliver sends one rendered message on one channel, between a pending and a
// final log row.
func (c *CMS) deliver(cc *ChannelContext, typeKey, key string, channel Channel, to Recipient, rendered *Rendered, renderErr error) (Delivery, error) {
	d := Delivery{Channel: key, Recipient: to.address(key), Rendering: renderErr != nil}
	logID, err := c.store.openNotificationLog(cc, typeKey, key, to, d.Recipient)
	if err != nil {
		return d, err
	}
	sendErr := renderErr
	if sendErr == nil {
		sendErr = channel.Send(cc, *rendered, to)
	}
	if sendErr != nil {
		d.Error = sendErr.Error()
		slog.ErrorContext(cc, "notifications.delivery_failed", "type", typeKey, "channel", key, "error", d.Error)
	}

	return d, c.store.closeNotificationLog(cc, logID, d.Error)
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
