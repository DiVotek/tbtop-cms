package cms

import (
	"context"
	"encoding/json"
	netmail "net/mail"
	"slices"
	"strings"

	"go.laravel.com/db"
	"go.laravel.com/schema"
)

/* Who gets which notification on which channel.

Settings → Notifications ticks each type's channels for the whole site: the
buyer's mail (its own tick for a CustomerMail type, such as a placed order),
the Telegram groups, and every admin who has not chosen for themselves. Each admin's profile has the same grid for their own bell, the
mail to their account's address and their own Telegram chat; a type they
never saved follows the site's ticks (and their own chat, once linked, gets
every staff type). The extra addresses on Settings → Notifications (a shared
support@ box, an accountant) belong to no admin: each gets the types picked
for it, or, as saved before an address had types, every type mailed by the
site's ticks.

The cms filters the routes in Notify: a notification's Messages builds every
channel anyone gets (EnabledChannels), and each recipient keeps only the
routes its type goes to. */

// channelPicks are an admin's own channels by type key.
type channelPicks map[string][]string

// adminChannelKeys are the channels an admin picks for themselves.
var adminChannelKeys = []string{"bell", "mail", "telegram"}

// addProfileNotifications: the channels each admin picked by type.
func addProfileNotifications(ctx context.Context) error {
	exists, err := schema.HasColumn(ctx, tableProfiles, "notifications")
	if err != nil || exists {
		return err
	}

	return schema.Alter(ctx, tableProfiles, func(t *schema.Blueprint) {
		t.JSON("notifications").Nullable()
	})
}

// parsePicks reads a profile's notifications column.
func parsePicks(raw *string) channelPicks {
	picks := channelPicks{}
	if raw != nil {
		_ = json.Unmarshal([]byte(*raw), &picks)
	}

	return picks
}

// adminPicks are every admin's own picks, by user id.
func (c *CMS) adminPicks(ctx context.Context) (map[string]channelPicks, error) {
	rows, err := db.Table(tableProfiles).Select("user_id", "notifications").Get[struct {
		UserID        string  `db:"user_id"`
		Notifications *string `db:"notifications"`
	}](ctx)
	if err != nil {
		return nil, err
	}
	out := make(map[string]channelPicks, len(rows))
	for _, r := range rows {
		out[r.UserID] = parsePicks(r.Notifications)
	}

	return out, nil
}

// siteChannels are typeKey's ticks on Settings → Notifications, else its defaults.
func (c *CMS) siteChannels(typeKey string, settings map[string]any) []string {
	var defaults []string
	if t, ok := c.notificationTypes[typeKey]; ok {
		defaults = typeDefaultChannels(t)
	}

	return enabledChannels(typeKey, defaults, settings)
}

// adminChannels are the channels typeKey reaches an admin on: their own
// pick, else the site's bell and mail ticks, and their own chat for a staff
// type (the site's Telegram tick is for the groups).
func (c *CMS) adminChannels(picks channelPicks, typeKey string, settings map[string]any) []string {
	if picked, ok := picks[typeKey]; ok {
		return picked
	}
	var out []string
	for _, ch := range c.siteChannels(typeKey, settings) {
		if ch == "bell" || ch == "mail" {
			out = append(out, ch)
		}
	}
	if slices.Contains(c.staffTypeKeys(), typeKey) {
		out = append(out, "telegram")
	}

	return out
}

// staffTypeKeys are the types an admin picks channels for: the ones that
// reach the team's bell by default (a buyer's own mail, such as a review
// request, does not).
func (c *CMS) staffTypeKeys() []string {
	var keys []string
	for _, key := range c.typeKeys {
		if slices.Contains(typeDefaultChannels(c.notificationTypes[key]), "bell") {
			keys = append(keys, key)
		}
	}

	return keys
}

// extraAddress is one of the extra mail addresses on Settings →
// Notifications: Types nil gets every type the site mails.
type extraAddress struct {
	Email string
	Types []string
}

// extraAddresses are the valid notifications.mail.recipients: each an
// {email, types} entry, or a bare address as saved before addresses had types.
func extraAddresses(settings map[string]any) []extraAddress {
	var out []extraAddress
	add := func(email string, types []string) {
		email = strings.TrimSpace(email)
		if a, err := netmail.ParseAddress(email); err == nil && a.Address == email &&
			!slices.ContainsFunc(out, func(e extraAddress) bool { return strings.EqualFold(e.Email, email) }) {
			out = append(out, extraAddress{Email: email, Types: types})
		}
	}
	if list, ok := settings["notifications.mail.recipients"].([]any); ok {
		for _, item := range list {
			if entry, ok := item.(map[string]any); ok {
				email, _ := entry["email"].(string)
				add(email, append([]string{}, listSetting(entry["types"])...))
			} else if email, ok := item.(string); ok {
				add(email, nil)
			}
		}

		return out
	}
	for _, email := range listSetting(settings["notifications.mail.recipients"]) {
		add(email, nil)
	}

	return out
}

// mailsType is whether an extra address gets typeKey.
func (e extraAddress) mailsType(c *CMS, typeKey string, settings map[string]any) bool {
	if e.Types == nil {
		return slices.Contains(c.siteChannels(typeKey, settings), "mail")
	}

	return slices.Contains(e.Types, typeKey)
}

// routeRecipients keeps each recipient's routes that typeKey goes to: a
// customer by the site's ticks (its own mail tick for a [CustomerMail] type),
// an admin's (User, else Bell) by their own channels, none for a section they
// may not open, an extra address by its types (no second mail to a mailed admin), any other (a group chat) by the site's ticks. A recipient
// left with no route is dropped.
func (c *CMS) routeRecipients(ctx context.Context, typeKey string, to []Recipient) ([]Recipient, error) {
	settings, err := c.store.settingsMap(ctx)
	if err != nil {
		return nil, err
	}
	var picks map[string]channelPicks
	site := c.siteChannels(typeKey, settings)
	customer := site
	if c.mailsCustomer(typeKey) {
		customer = nil
		if slices.Contains(site, ChannelCustomerMail) {
			customer = []string{"mail"}
		}
	}
	mayOpen := c.sectionAccess(ctx, c.typeAbility(typeKey))
	out := make([]Recipient, 0, len(to))
	for _, r := range to {
		channels := site
		if r.Audience == AudienceCustomer {
			channels = customer
		} else if user := r.adminID(); user != "" {
			if !mayOpen(user) {
				continue
			}
			if picks == nil {
				if picks, err = c.adminPicks(ctx); err != nil {
					return nil, err
				}
			}
			channels = c.adminChannels(picks[user], typeKey, settings)
		} else if r.Types != nil {
			channels = nil
			if slices.Contains(r.Types, typeKey) {
				channels = []string{"mail"}
			}
		}
		if !slices.Contains(channels, "mail") {
			r.Email = ""
		}
		if !slices.Contains(channels, "telegram") {
			r.ChatID = ""
		}
		if !slices.Contains(channels, "bell") {
			r.Bell = ""
		}
		if r.Email != "" || r.ChatID != "" || r.Bell != "" {
			out = append(out, r)
		}
	}

	return withoutAdminAddresses(out), nil
}

// withoutAdminAddresses drops an additional address that is the account address
// of an admin mailed the same notification: one person, one mail.
func withoutAdminAddresses(routed []Recipient) []Recipient {
	mailed := map[string]bool{}
	for _, r := range routed {
		if r.Email != "" && r.adminID() != "" {
			mailed[strings.ToLower(r.Email)] = true
		}
	}

	return slices.DeleteFunc(routed, func(r Recipient) bool {
		return r.Audience == AudienceStaff && r.adminID() == "" && r.Email != "" && r.ChatID == "" && mailed[strings.ToLower(r.Email)]
	})
}

// adminID is the admin whose own picks the recipient's routes follow.
func (r Recipient) adminID() string {
	if r.User != "" {
		return r.User
	}

	return r.Bell
}

// channelsFor are the channels typeKey goes out on for anyone: the site's
// ticks, every admin's own and mail while an extra address picked the type.
func (c *CMS) channelsFor(ctx context.Context, typeKey string, settings map[string]any) ([]string, error) {
	enabled := slices.Clone(c.siteChannels(typeKey, settings))
	add := func(ch string) {
		if !slices.Contains(enabled, ch) {
			enabled = append(enabled, ch)
		}
	}
	admins, err := c.admins(ctx)
	if err != nil {
		return nil, err
	}
	picks, err := c.adminPicks(ctx)
	if err != nil {
		return nil, err
	}
	for _, a := range admins {
		for _, ch := range c.adminChannels(picks[a.ID], typeKey, settings) {
			add(ch)
		}
	}
	for _, e := range extraAddresses(settings) {
		if e.mailsType(c, typeKey, settings) {
			add("mail")
		}
	}
	if slices.Contains(enabled, ChannelCustomerMail) {
		add("mail")
	}

	return enabled, nil
}
