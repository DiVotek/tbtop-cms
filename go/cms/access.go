package cms

import (
	"context"
	"log/slog"
	"net/http"
	"slices"
	"strings"

	"go.laravel.com/auth"
	"go.laravel.com/db"
	"go.laravel.com/web"
)

/* Who may use the cms admin: a host user with a tbtop_user_profiles row, the
first one the owner (never revoked). A port of PHP AdminAccess +
EnsureCmsAdmin: the host owns its users and the sign-in, the cms gates its
panel (CMS.Admin adds the gate to Panel.Middleware) and grants access with
cms:admin:create / grant / revoke. No CmsAdmin override or access log yet. */

// profileRow is a tbtop_user_profiles row.
type profileRow struct {
	UserID  string  `db:"user_id"`
	IsOwner bool    `db:"is_owner"`
	Locale  *string `db:"locale"`
}

func (store) adminProfile(ctx context.Context, userID string) (*profileRow, error) {
	rows, err := db.Table(tableProfiles).Select("user_id", "is_owner", "locale").WhereEq("user_id", userKeyValue(userID)).Limit(1).Get[profileRow](ctx)
	if err != nil || len(rows) == 0 {
		return nil, err
	}

	return &rows[0], nil
}

// IsAdmin reports whether the host user userID may use the cms admin.
func (c *CMS) IsAdmin(ctx context.Context, userID string) (bool, error) {
	p, err := c.store.adminProfile(ctx, userID)

	return p != nil, err
}

// GrantAdmin gives userID access to the cms admin. granted is false when it
// had access already; owner is true when it became the owner (the first
// admin does).
func (c *CMS) GrantAdmin(ctx context.Context, userID string) (granted, owner bool, err error) {
	err = db.Transaction(ctx, func(ctx context.Context) error {
		existing, err := c.store.adminProfile(ctx, userID)
		if err != nil || existing != nil {
			return err
		}
		count, err := db.Table(tableProfiles).Count(ctx)
		if err != nil {
			return err
		}
		at := now(ctx)
		granted, owner = true, count == 0

		return db.Table(tableProfiles).Insert(ctx, db.Values{
			"user_id": userKeyValue(userID), "is_owner": owner, "created_at": at, "updated_at": at,
		})
	})
	if granted {
		slog.InfoContext(ctx, "tbtop-cms: admin access granted", "user_id", userID, "owner", owner)
	}

	return granted, owner, err
}

// Revoked is what RevokeAdmin did.
type Revoked int

const (
	// RevokedAccess took the user's access.
	RevokedAccess Revoked = iota
	// RevokedOwner did nothing: the owner keeps access.
	RevokedOwner
	// RevokedNotAdmin did nothing: the user had no access.
	RevokedNotAdmin
)

// RevokeAdmin takes cms admin access from userID, unless it is the owner.
func (c *CMS) RevokeAdmin(ctx context.Context, userID string) (Revoked, error) {
	p, err := c.store.adminProfile(ctx, userID)
	switch {
	case err != nil:
		return 0, err
	case p == nil:
		return RevokedNotAdmin, nil
	case p.IsOwner:
		return RevokedOwner, nil
	}
	if _, err := db.Table(tableProfiles).WhereEq("user_id", userKeyValue(userID)).Delete(ctx); err != nil {
		return 0, err
	}
	slog.InfoContext(ctx, "tbtop-cms: admin access revoked", "user_id", userID)

	return RevokedAccess, nil
}

// adminGate answers 403 to a signed-in user without cms admin access. Guests
// pass: the panel sends them to its LoginPath. Logout stays open so a
// refused user can sign out. For an admin it seeds the session's locale from
// the profile when the session has none (a fresh sign-in), and hands the
// profile page the theme cookie.
type adminGate struct {
	c       *CMS
	logout  string
	locales []string
}

func (g adminGate) Handle(r *web.Request, next web.Next) *web.Response {
	userID := auth.ID(r.Context())
	if userID == "" || strings.TrimRight(r.URL.Path, "/") == g.logout {
		return next(r)
	}
	p, err := g.c.store.adminProfile(r.Context(), userID)
	if err != nil {
		return web.Fail(err)
	}
	if p == nil {
		return web.Abort(http.StatusForbidden)
	}
	if r.HasSession() && !r.Session().Has(sessionLocale) && p.Locale != nil && slices.Contains(g.locales, *p.Locale) {
		r.Session().Put(sessionLocale, *p.Locale)
	}
	if theme := r.CookieValue(themeCookie); theme != "" {
		r = r.WithContext(context.WithValue(r.Context(), themeKey{}, theme))
	}

	return next(r)
}
