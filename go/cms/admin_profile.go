package cms

import (
	"context"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/DiVotek/tbtop/packages/go/admin"
	"go.laravel.com/auth"
	"go.laravel.com/db"
	"go.laravel.com/hash"
	"go.laravel.com/session"
)

/* The profile page: three tabs, each its own form, so one failing section
never blocks the others. Personal info (the display name), the password
(written to the host's users table) and preferences (the admin language and
theme). A port of PHP ProfilePage + ProfileForms + ProfileActions, without
the audit log.

An admin action sees only the request, so adminSession hands it the
session and a cookie jar through the context: saving preferences writes the
locale and the theme there, as PHP's action does, and adminSession attaches
the jar's cookies to the response. adminSession also seeds the session's
locale from the profile, as PHP's SeedsLocaleFromProfile does on login, and
hands the page the theme cookie. */

// themeCookie is the admin client's theme cookie: plain text, read by its JS.
const themeCookie = "tbtop_theme"

// themes are the theme modes the admin client understands.
var themes = []string{"system", "light", "dark"}

// sessionLocale is the session key the admin's locale switch reads.
const sessionLocale = "tbtop.locale"

// currentPasswordRule checks a field against the signed-in user's password.
const currentPasswordRule = "cms_current_password"

// themeKey carries the request's theme cookie from adminSession to the page.
type themeKey struct{}

func (c *CMS) profilePage() *admin.Page {
	return &admin.Page{
		Path: "profile", Name: "cms.profile", Title: "Profile", TitleFn: trFn("profile.title"),
		SubtitleFn: trFn("profile.subtitle"),
		Breadcrumbs: func(ctx *admin.PageCtx) []admin.Crumb {
			return []admin.Crumb{{Label: tr(ctx.Ctx, "profile.title")}}
		},
		View: c.profileView,
	}
}

// profileMenuItem is the Profile link of the panel's user menu.
func (c *CMS) profileMenuItem() admin.NavLink {
	return admin.NavLink{Label: "Profile", LabelFn: navFn("profile.title"), URL: c.cfg.AdminPath + "/profile", Icon: "user"}
}

func (c *CMS) profileView(s *admin.S, ctx *admin.PageCtx) (admin.Node, error) {
	userID := auth.ID(ctx)
	profile, err := c.store.profileDetails(ctx, c.cfg.UsersTable, userID)
	if err != nil {
		return nil, err
	}
	t := func(key string) string { return tr(ctx.Ctx, key) }
	save := func(name, label string) admin.Node {
		return s.Flex(s.Spacer(), s.Action(name).Label(label).Color(admin.ColorPrimary).Submit()).Justify("end")
	}

	personal := s.Form("profile",
		s.Text("display_name").Label(t("profile.fields.display_name")).Rules("nullable|max:255"),
		// The email is the host's: shown for context, never edited here.
		s.Text("email").Label(t("profile.fields.email")).SetMeta("disabled", true),
		save("save_profile", t("profile.actions.save")),
	).Record(map[string]any{"display_name": profile.DisplayName, "email": profile.Email}).
		OnSubmit(func(actx *admin.ActionCtx, in map[string]any) (admin.Outcome, error) {
			name, _ := in["display_name"].(string)
			if err := c.store.updateProfile(actx, auth.ID(actx), db.Values{"display_name": nullable(name)}); err != nil {
				return nil, err
			}
			if err := c.auditProfileChange(actx, "display_name", nullable(profile.DisplayName), nullable(name)); err != nil {
				return nil, err
			}

			return admin.NewEffects().Notify(tr(actx.Ctx, "profile.actions.saved")), nil
		})
	tabs := []*admin.TabSpec{s.Tab(t("profile.sections.personal")).Name("personal").Children(personal)}

	if !c.cfg.Profile.DisablePasswordChange {
		password := s.Form("password",
			s.Password("current_password").Label(t("profile.fields.current_password")).
				Rules("required|"+currentPasswordRule).SetMeta("autoComplete", "current-password"),
			s.Password("password").Label(t("profile.fields.new_password")).
				Rules("required|min:8|confirmed|different:current_password").SetMeta("autoComplete", "new-password"),
			s.Password("password_confirmation").Label(t("profile.fields.confirm_password")).
				Rules("required").SetMeta("autoComplete", "new-password"),
			save("update_password", t("profile.actions.update_password")),
		).OnSubmit(func(actx *admin.ActionCtx, in map[string]any) (admin.Outcome, error) {
			plain, _ := in["password"].(string)
			if err := c.setPassword(actx, auth.ID(actx), plain); err != nil {
				return nil, err
			}
			if err := c.auditPasswordChange(actx); err != nil {
				return nil, err
			}

			return admin.NewEffects().Notify(tr(actx.Ctx, "profile.actions.password_updated")).ResetForm(), nil
		})
		tabs = append(tabs, s.Tab(t("profile.sections.password")).Name("password").Children(password))
	}

	// A profile with no locale shows the one the panel renders in, so the
	// select is never blank and Save round-trips it.
	locale := profile.Locale
	if locale == "" {
		locale = ctx.Locale
	}
	localeOptions := make([]admin.Choice, 0, len(c.uiLocales))
	for _, l := range c.uiLocales {
		localeOptions = append(localeOptions, admin.Opt(l, l))
	}
	themeOptions := make([]admin.Choice, 0, len(themes))
	for _, theme := range themes {
		themeOptions = append(themeOptions, admin.Opt(theme, t("profile.theme."+theme)))
	}
	preferences := s.Form("preferences",
		s.Select("locale").Label(t("profile.fields.locale")).Options(localeOptions...).Rules("nullable|in:"+strings.Join(c.uiLocales, ",")),
		s.Select("theme").Label(t("profile.fields.theme")).Options(themeOptions...).Rules("nullable|in:"+strings.Join(themes, ",")),
		save("save_preferences", t("profile.actions.save")),
	).Record(map[string]any{"locale": locale, "theme": requestTheme(ctx)}).
		OnSubmit(func(actx *admin.ActionCtx, in map[string]any) (admin.Outcome, error) {
			locale, _ := in["locale"].(string)
			if err := c.store.updateProfile(actx, auth.ID(actx), db.Values{"locale": nullable(locale)}); err != nil {
				return nil, err
			}
			if err := c.auditProfileChange(actx, "locale", nullable(profile.Locale), nullable(locale)); err != nil {
				return nil, err
			}
			theme, _ := in["theme"].(string)
			applyPreferences(actx, locale, theme)

			return admin.NewEffects().Notify(tr(actx.Ctx, "profile.actions.saved")).Redirect(c.cfg.AdminPath + "/profile"), nil
		})
	tabs = append(tabs, s.Tab(t("profile.sections.preferences")).Name("preferences").Children(preferences))

	// A compact column: the panel runs full width.
	return s.Stack(s.Tabs(tabs...)).Class("mx-auto w-full max-w-2xl"), nil
}

// requestTheme is the theme cookie adminSession read, "system" when unset.
func requestTheme(ctx context.Context) string {
	if theme, _ := ctx.Value(themeKey{}).(string); slices.Contains(themes, theme) {
		return theme
	}

	return "system"
}

// requestJar is the session and the cookies adminSession hands an admin
// action through the context, for writes an action can't make itself.
type requestJar struct {
	session *session.Session
	cookies []*http.Cookie
}

// jarKey carries the request's jar from adminSession to an action.
type jarKey struct{}

// applyPreferences puts the saved locale in the session (none forgets it)
// and the picked theme in its cookie.
func applyPreferences(ctx context.Context, locale, theme string) {
	jar, _ := ctx.Value(jarKey{}).(*requestJar)
	if jar == nil {
		return
	}
	if jar.session != nil {
		if locale != "" {
			jar.session.Put(sessionLocale, locale)
		} else {
			jar.session.Forget(sessionLocale)
		}
	}
	if slices.Contains(themes, theme) {
		jar.cookies = append(jar.cookies, &http.Cookie{
			Name: themeCookie, Value: theme, Path: "/", MaxAge: int((365 * 24 * time.Hour).Seconds()), SameSite: http.SameSiteLaxMode,
		})
	}
}

// setPassword hashes plain into the host user's password column.
func (c *CMS) setPassword(ctx context.Context, userID, plain string) error {
	hashed, err := hash.Make(ctx, plain)
	if err != nil {
		return err
	}
	_, err = db.Table(c.cfg.UsersTable).WhereEq("id", userKeyValue(userID)).
		Update(ctx, db.Values{"password": hashed, "updated_at": now(ctx)})

	return err
}

// checkCurrentPassword is the cms_current_password rule: the value is the
// signed-in user's password.
func (c *CMS) checkCurrentPassword(ctx *admin.Ctx, value any, _ []string, _ string) (bool, string, error) {
	plain, _ := value.(string)
	if plain == "" {
		return true, "", nil
	}
	hashed, err := db.Table(c.cfg.UsersTable).WhereEq("id", userKeyValue(auth.ID(ctx))).Limit(1).Pluck[string](ctx, "password")
	if err != nil || len(hashed) == 0 {
		return false, "", err
	}

	return hash.Check(plain, hashed[0]), "", nil
}

// profileDetails is what the profile page shows of a user.
type profileDetails struct {
	DisplayName, Email, Locale string
}

func (store) profileDetails(ctx context.Context, usersTable, userID string) (profileDetails, error) {
	var out profileDetails
	rows, err := db.Table(tableProfiles).Select("display_name", "locale").WhereEq("user_id", userKeyValue(userID)).Limit(1).
		Get[struct {
		DisplayName *string `db:"display_name"`
		Locale      *string `db:"locale"`
	}](ctx)
	if err != nil {
		return out, err
	}
	if len(rows) > 0 {
		out.DisplayName, out.Locale = derefString(rows[0].DisplayName), derefString(rows[0].Locale)
	}
	emails, err := db.Table(usersTable).WhereEq("id", userKeyValue(userID)).Limit(1).Pluck[string](ctx, "email")
	if err != nil {
		return out, err
	}
	if len(emails) > 0 {
		out.Email = emails[0]
	}

	return out, nil
}

// updateProfile writes the user's profile, creating it when there is none
// (PHP CurrentAdmin::profile()->save(): an admin Config.IsAdmin lets in may
// have no row yet).
func (store) updateProfile(ctx context.Context, userID string, values db.Values) error {
	at := now(ctx)
	values["updated_at"] = at
	// Counted, not read off Update: MySQL reports an unchanged row as 0 affected.
	n, err := db.Table(tableProfiles).WhereEq("user_id", userKeyValue(userID)).Count(ctx)
	if err != nil {
		return err
	}
	if n > 0 {
		_, err = db.Table(tableProfiles).WhereEq("user_id", userKeyValue(userID)).Update(ctx, values)

		return err
	}
	values["user_id"], values["is_owner"], values["created_at"] = userKeyValue(userID), false, at

	return db.Table(tableProfiles).Insert(ctx, values)
}

// nullable is NULL for an empty string.
func nullable(s string) any {
	if s == "" {
		return nil
	}

	return s
}

func derefString(s *string) string {
	if s == nil {
		return ""
	}

	return *s
}
