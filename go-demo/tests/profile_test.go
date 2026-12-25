package tests

import (
	"net/url"
	"testing"

	"github.com/DiVotek/tbtop/packages/go/admin/admintest"
	"go.laravel.com/db"
	"go.laravel.com/hash"
	"go.laravel.com/laraveltest"
	"go.laravel.com/webtest"
)

func TestTheProfileSavesTheDisplayName(t *testing.T) {
	client, panel := blogAdmin(t)
	page := panel.Page("profile").AssertOK()
	page.Form("profile").Fill(admintest.Bag{"display_name": "Ada"}).Submit().AssertHasNoErrors().AssertNotified("Saved")
	if got := column(t, client, "tbtop_user_profiles", "display_name", "user_id", user(t, client, "admin@example.com").ID); got != "Ada" {
		t.Errorf("display_name = %v", got)
	}
}

// A new password ends the other sessions, not the one it was changed in: on
// the profile and in the admin's own row of Users.
func TestANewPasswordKeepsThisSession(t *testing.T) {
	client := newClient(t)
	owner := adminUser(t, client, "owner@example.com")
	signIn := func(password string) *laraveltest.Client {
		b := client.NewBrowser().WithoutRedirects()
		b.Post("/admin/login", url.Values{"email": {"owner@example.com"}, "password": {password}}).AssertAuthenticated()

		return b
	}
	here, elsewhere := signIn("secret-password"), signIn("secret-password")
	elsewhere.Get("/admin/profile").AssertOK()
	panel := admintest.New(t, here.Client, "/admin")
	panel.Page("profile").Form("password").Fill(admintest.Bag{
		"current_password": "secret-password", "password": "new-password", "password_confirmation": "new-password",
	}).Submit().AssertHasNoErrors()
	here.Get("/admin/profile").AssertOK()
	elsewhere.Get("/admin/profile").AssertStatus(302)

	panel.Page("cms/users").Table("users").OpenRowAction("userEdit", owner.ID).Fill(admintest.Bag{"password": "third-password"}).
		CallAction("userEditSave").AssertHasNoErrors()
	here.Get("/admin/profile").AssertOK()
	signIn("third-password")
}

func TestThePasswordChangeChecksTheCurrentOne(t *testing.T) {
	client, panel := blogAdmin(t)
	form := func(bag admintest.Bag) *admintest.Result {
		return panel.Page("profile").Form("password").Fill(bag).Submit()
	}
	form(admintest.Bag{"current_password": "wrong-password", "password": "new-password", "password_confirmation": "new-password"}).
		AssertHasErrors("current_password")
	form(admintest.Bag{"current_password": "secret-password", "password": "secret-password", "password_confirmation": "secret-password"}).
		AssertHasErrors("password")
	form(admintest.Bag{"current_password": "secret-password", "password": "new-password", "password_confirmation": "new-password"}).
		AssertHasNoErrors().AssertNotified("Password updated.")
	if hashed, _ := column(t, client, "users", "password", "email", "admin@example.com").(string); !hash.Check("new-password", hashed) {
		t.Error("the new password must be saved")
	}
}

func TestPreferencesSetTheLocaleAndTheTheme(t *testing.T) {
	client, panel := blogAdmin(t)
	res := panel.Page("profile").Form("preferences").Fill(admintest.Bag{"locale": "uk", "theme": "dark"}).Submit().
		AssertHasNoErrors().AssertRedirect("/admin/profile").Response()
	if got := column(t, client, "tbtop_user_profiles", "locale", "user_id", user(t, client, "admin@example.com").ID); got != "uk" {
		t.Errorf("locale = %v", got)
	}
	// Plain text: the admin client reads the cookie in JS.
	if got := sessionCookie(t, &webtest.Response{Header: res.Header}, "tbtop_theme"); got != "dark" {
		t.Errorf("tbtop_theme = %q, want plain dark", got)
	}
	client.Get("/admin/profile").AssertOK().AssertSessionHas("tbtop.locale", "uk")
	// A session that already has a locale takes the new one from the action
	// itself: sign-in seeding fills only an empty session.
	panel.Page("profile").Form("preferences").Fill(admintest.Bag{"locale": "en", "theme": "light"}).Submit().AssertHasNoErrors()
	client.Get("/admin/profile").AssertOK().AssertSessionHas("tbtop.locale", "en")
	panel.Page("profile").Form("preferences").Fill(admintest.Bag{"theme": "sepia"}).Submit().AssertHasErrors("theme")
	// The old round trip through a GET route is gone.
	client.WithoutRedirects().Get("/admin/profile/preferences?theme=dark").AssertNotFound()
}

func TestASignedInAdminGetsTheProfileLocale(t *testing.T) {
	client, _ := blogAdmin(t)
	if _, err := db.Table("tbtop_user_profiles").WhereEq("user_id", user(t, client, "admin@example.com").ID).Update(client.Context(), db.Values{"locale": "uk"}); err != nil {
		t.Fatal(err)
	}
	client.Get("/admin/cms/pages").AssertOK().AssertSessionHas("tbtop.locale", "uk")
}
