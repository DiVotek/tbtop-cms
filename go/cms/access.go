package cms

import (
	"context"
	"github.com/DiVotek/tbtop/packages/go/admin"
	"log/slog"
	"net/http"
	"reflect"
	"slices"

	"go.laravel.com/auth"
	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/web"
)

/* Who may use the cms admin: a host user with a tbtop_user_profiles row, the
first one the owner (never revoked). The host owns its users and the sign-in,
the cms gates its panel (CMS.ExtendPanel adds gate to Panel.Gates) and grants
access with cms:admin:create / grant / revoke. No CmsAdmin override or access
log yet. */

// profileRow is a tbtop_user_profiles row.
type profileRow struct {
	UserID  string  `db:"user_id"`
	IsOwner bool    `db:"is_owner"`
	Locale  *string `db:"locale"`
	Name    *string `db:"display_name"`
}

func (store) adminProfile(ctx context.Context, userID string) (*profileRow, error) {
	return firstRow[profileRow](ctx, db.Table(tableProfiles).Select("user_id", "is_owner", "locale", "display_name").WhereEq("user_id", userKeyValue(userID)))
}

// IsAdmin reports whether the host user userID may use the cms admin:
// Config.IsAdmin when the host set it, else a tbtop_user_profiles row.
func (c *CMS) IsAdmin(ctx context.Context, userID string) (bool, error) {
	if c.cfg.IsAdmin != nil {
		return c.cfg.IsAdmin(ctx, userID)
	}
	p, err := c.store.adminProfile(ctx, userID)

	return p != nil, err
}

// accessManaged reports whether the host decides access (Config.IsAdmin).
func (c *CMS) accessManaged() bool { return c.cfg.IsAdmin != nil }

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

		_, err = createRow[ProfileRow](ctx, db.Values{
			"user_id": userKeyValue(userID), "is_owner": owner, "created_at": at, "updated_at": at,
		})

		return err
	})
	if granted {
		slog.InfoContext(ctx, "tbtop-cms: admin access granted", "user_id", userID, "owner", owner)
		err = c.auditAccess(ctx, userID, "access_granted", owner)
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
	rows, err := model.Query[ProfileRow]().WhereEq("user_id", userKeyValue(userID)).Get(ctx)
	if err != nil {
		return 0, err
	}
	for i := range rows {
		if err := model.Delete(ctx, &rows[i]); err != nil {
			return 0, err
		}
	}
	slog.InfoContext(ctx, "tbtop-cms: admin access revoked", "user_id", userID)

	return RevokedAccess, c.auditAccess(ctx, userID, "access_revoked", false)
}

// adminSession prepares a cms admin's request before the panel serves it:
// it seeds the session's locale from the profile when the session has none
// (a sign-in SignIn did not make, such as a remember-me cookie's), hands the profile page the theme cookie and keeps the
// profile for gate, so the request reads it once.
type adminSession struct {
	c       *CMS
	locales []string
}

// profileKey carries the request's profile lookup from adminSession to gate.
type profileKey struct{}

type profileLookup struct{ profile *profileRow }

// namedUser is Panel.User with the name the user set in their admin profile,
// which the panel's header shows: a copy of the host's user, of its own type.
// A user with no string Name field, or with its own AdminProps, stays as it is.
func namedUser(own func(r *web.Request) any) func(r *web.Request) any {
	if own == nil {
		return nil
	}

	return func(r *web.Request) any {
		user := own(r)
		lookup, _ := r.Context().Value(profileKey{}).(profileLookup)
		if lookup.profile == nil || derefString(lookup.profile.Name) == "" {
			return user
		}
		if _, ok := user.(interface{ AdminProps() map[string]any }); ok {
			return user
		}
		value := reflect.ValueOf(user)
		isPointer := value.Kind() == reflect.Pointer
		if isPointer {
			value = value.Elem()
		}
		if value.Kind() != reflect.Struct {
			return user
		}
		shown := reflect.New(value.Type())
		shown.Elem().Set(value)
		name := shown.Elem().FieldByName("Name")
		if name.Kind() != reflect.String || !name.CanSet() {
			return user
		}
		name.SetString(*lookup.profile.Name)
		if isPointer {
			return shown.Interface()
		}

		return shown.Elem().Interface()
	}
}

func (m adminSession) Handle(r *web.Request, next web.Next) *web.Response {
	if theme := r.CookieValue(themeCookie); theme != "" {
		r = r.WithContext(context.WithValue(r.Context(), themeKey{}, theme))
	}
	jar := &requestJar{}
	if r.HasSession() {
		jar.session = r.Session()
	}
	r = r.WithContext(context.WithValue(r.Context(), jarKey{}, jar))
	res := m.prepare(r, next)
	for _, cookie := range jar.cookies {
		res = res.WithCookie(cookie)
	}

	return res
}

// prepare seeds the locale and keeps the profile for gate, then serves r.
func (m adminSession) prepare(r *web.Request, next web.Next) *web.Response {
	userID := auth.ID(r.Context())
	if userID == "" {
		return next(r)
	}
	p, err := m.c.store.adminProfile(r.Context(), userID)
	if err != nil {
		return web.Fail(err)
	}
	r = r.WithContext(context.WithValue(r.Context(), profileKey{}, profileLookup{p}))
	if p != nil && r.HasSession() && !r.Session().Has(sessionLocale) && p.Locale != nil && slices.Contains(m.locales, *p.Locale) {
		r.Session().Put(sessionLocale, *p.Locale)
	}

	return next(r)
}

// gate is the cms panel gate: a signed-in user without a tbtop_user_profiles
// row (or refused by Config.IsAdmin) gets 403. The admin sends guests to its
// LoginPath and keeps logout open, so a refused user can sign out.
func (c *CMS) gate(r *web.Request, _ any) error {
	userID := auth.ID(r.Context())
	if userID == "" {
		return nil
	}
	lookup, cached := r.Context().Value(profileKey{}).(profileLookup)
	if !cached {
		p, err := c.store.adminProfile(r.Context(), userID)
		if err != nil {
			return err
		}
		lookup.profile = p
	}
	allowed := lookup.profile != nil
	if c.accessManaged() {
		ok, err := c.cfg.IsAdmin(r.Context(), userID)
		if err != nil {
			return err
		}
		allowed = ok
	}
	if !allowed {
		return &admin.HTTPError{Status: http.StatusForbidden, Message: "This action is unauthorized."}
	}

	return nil
}
