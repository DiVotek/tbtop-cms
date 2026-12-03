package cms

import (
	"context"
	"encoding/json"
	"slices"

	"github.com/DiVotek/tbtop/packages/go/admin"
	"go.laravel.com/db"
)

/* The admin bell lives on Laravel's notifications table, as PHP's bell
(the database channel): the panel's own NotificationStore reads it, and
BellChannel writes through that same store, one row per admin. ExtendPanel
turns the bell on with admin.SQLNotifications when the host has no store; a
host store of its own gets the cms's entries too. */

// BellUser is the admin a bell entry is for, as a NotificationStore's Send
// gets it from the cms: admin.SQLNotifications reads its id like a panel user's.
type BellUser struct{ ID string }

// AdminProps is the user as the admin reads it: its id.
func (u BellUser) AdminProps() map[string]any { return map[string]any{"id": u.ID} }

// defaultBell is the bell's store when the host has none: Laravel's
// notifications table, notifiable_type the host's user model.
func (c *CMS) defaultBell() admin.NotificationStore {
	return admin.SQLNotifications{NotifiableType: c.cfg.API.TokenableType, KeyOf: bellKey}
}

// bellKey is notifiable_id: the user's id, a number when it is one.
func bellKey(user any) any {
	var props map[string]any
	if p, ok := user.(interface{ AdminProps() map[string]any }); ok {
		props = p.AdminProps()
	} else if raw, err := json.Marshal(user); err == nil {
		_ = json.Unmarshal(raw, &props)
	}
	switch id := props["id"].(type) {
	case string:
		return userKeyValue(id)
	case float64:
		return int64(id)
	case int64, int:
		return id
	}

	return nil
}

// bell is the store bell entries go to: the panel's, else the default.
func (c *CMS) bell() admin.NotificationStore {
	if c.bellStore != nil {
		return c.bellStore
	}

	return c.defaultBell()
}

// adminRecipient is one cms admin: their id and the locale they read.
type adminRecipient struct {
	ID, Locale string
}

// admins are every user with cms admin access, each in their own UI locale:
// the profile's when the panel still offers it, else the panel default (PHP
// AdminUsers + AdminLocales::forAdmins).
func (c *CMS) admins(ctx context.Context) ([]adminRecipient, error) {
	rows, err := db.Table(tableProfiles).Select("user_id", "is_owner", "locale").OrderBy("id").Get[profileRow](ctx)
	if err != nil {
		return nil, err
	}
	if c.accessManaged() {
		return c.managedAdmins(ctx, rows)
	}
	out := make([]adminRecipient, len(rows))
	for i, r := range rows {
		out[i] = adminRecipient{ID: r.UserID, Locale: c.adminLocale(r.Locale)}
	}

	return out, nil
}

// adminLocale is stored when the panel offers it, else the panel default.
func (c *CMS) adminLocale(stored *string) string {
	if stored != nil && slices.Contains(c.uiLocales, *stored) {
		return *stored
	}

	return c.uiDefault()
}

// uiDefault is the panel's default UI locale (Panel.Locale), else its first.
func (c *CMS) uiDefault() string {
	if c.uiLocale != "" && slices.Contains(c.uiLocales, c.uiLocale) {
		return c.uiLocale
	}
	if len(c.uiLocales) > 0 {
		return c.uiLocales[0]
	}

	return "en"
}

// managedAdmins are the users Config.IsAdmin lets in, scanned in chunks of
// the users table since only the host can answer (PHP AdminUsers::all in
// CmsAdmin mode), each in their profile's locale when they have one.
func (c *CMS) managedAdmins(ctx context.Context, profiles []profileRow) ([]adminRecipient, error) {
	locales := map[string]*string{}
	for _, p := range profiles {
		locales[p.UserID] = p.Locale
	}
	var out []adminRecipient
	for chunk, err := range db.Table(c.cfg.UsersTable).Select("id").ChunkByID[struct {
		ID string `db:"id"`
	}](ctx, 500, "id") {
		if err != nil {
			return nil, err
		}
		for _, u := range chunk {
			ok, err := c.cfg.IsAdmin(ctx, u.ID)
			if err != nil {
				return nil, err
			}
			if ok {
				out = append(out, adminRecipient{ID: u.ID, Locale: c.adminLocale(locales[u.ID])})
			}
		}
	}

	return out, nil
}
