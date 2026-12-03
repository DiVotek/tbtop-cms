package tests

import (
	"net/http"
	"net/url"
	"testing"

	"go.laravel.com/config"
	"go.laravel.com/db"
	"go.laravel.com/laraveltest"
	"go.laravel.com/webtest"

	"demo/bootstrap"
)

func TestGuestsGoToTheHostsSignIn(t *testing.T) {
	client := newClient(t)
	client.WithoutRedirects().Get("/admin/cms/pages").AssertRedirect("/admin/login")
}

func TestASignedInUserWithoutAccessIsRefused(t *testing.T) {
	client := newClient(t)
	adminUser(t, client, "owner@example.com")
	insertUser(t, client, "visitor@example.com")
	client.ActingAs(user(t, client, "visitor@example.com")).Get("/admin/cms/pages").AssertForbidden()
	client.ActingAs(user(t, client, "owner@example.com")).Get("/admin/cms/pages").AssertOK()
}

func TestTheFirstAdminIsTheOwnerAndKeepsAccess(t *testing.T) {
	client := newClient(t)
	client.Command("cms:admin:create owner@example.com --password=secret-password").
		AssertSuccessful().AssertErrorOutputContains("Granted CMS admin access to owner@example.com (the owner).")
	client.Command("cms:admin:create editor@example.com").
		AssertSuccessful().AssertErrorOutputContains("Generated password: ").AssertErrorOutputMissing("(the owner)")

	client.Command("cms:admin:revoke owner@example.com").
		AssertFailed().AssertErrorOutputContains("owner@example.com is the protected owner and cannot be revoked.")
	client.Command("cms:admin:revoke editor@example.com").
		AssertSuccessful().AssertErrorOutputContains("Revoked CMS admin access from editor@example.com.")
	client.Command("cms:admin:revoke editor@example.com").AssertSuccessful().AssertErrorOutputContains("nothing to revoke")
	client.Command("cms:admin:grant editor@example.com").AssertSuccessful()
	client.Command("cms:admin:grant nobody@example.com").AssertFailed().AssertErrorOutputContains("No user found for nobody@example.com.")
	client.Command("cms:admin:create not-an-email").AssertFailed().AssertErrorOutputContains("The email must be a valid email address.")
	client.Command("cms:admin:create short@example.com --password=short").AssertFailed().
		AssertErrorOutputContains("The password must be at least 8 characters.")

	if n, _ := db.Table("tbtop_user_profiles").Count(client.Context()); n != 2 {
		t.Errorf("%d profiles, want 2", n)
	}
}

func TestSignInIsRateLimitedPerEmailAndIP(t *testing.T) {
	client := newClient(t).WithoutRedirects()
	wrong := url.Values{"email": {"a@example.com"}, "password": {"wrong"}}
	for range 5 {
		client.Post("/admin/login", wrong).AssertInvalidMessage("email", "These credentials do not match our records.")
	}
	client.Post("/admin/login", wrong).AssertInvalidMessage("email", "Too many login attempts. Please try again in ")
	client.Post("/admin/login", url.Values{"email": {"b@example.com"}, "password": {"wrong"}}).
		AssertInvalidMessage("email", "These credentials do not match our records.")
}

func TestASuccessfulSignInClearsTheFailures(t *testing.T) {
	client := newClient(t)
	adminUser(t, client, "owner@example.com")
	browser := client.WithoutRedirects()
	wrong := url.Values{"email": {"owner@example.com"}, "password": {"wrong"}}
	for range 4 {
		browser.Post("/admin/login", wrong).AssertInvalid("email")
	}
	browser.Post("/admin/login", url.Values{"email": {"owner@example.com"}, "password": {"secret-password"}}).
		AssertValid().AssertAuthenticated()
	browser.Post("/admin/logout", nil).AssertGuest()
	for range 5 {
		browser.Post("/admin/login", wrong).AssertInvalidMessage("email", "These credentials do not match our records.")
	}
}

func TestAUserWithoutAccessCannotSignIn(t *testing.T) {
	client := newClient(t)
	adminUser(t, client, "owner@example.com")
	client.Command("cms:admin:create visitor@example.com --password=secret-password").AssertSuccessful()
	client.Command("cms:admin:revoke visitor@example.com").AssertSuccessful()
	client.WithoutRedirects().Post("/admin/login", url.Values{"email": {"visitor@example.com"}, "password": {"secret-password"}}).
		AssertInvalidMessage("email", "These credentials do not match our records.").AssertGuest()
	client.WithoutRedirects().Get("/admin/cms/pages").AssertRedirect("/admin/login")
}

func TestAnAdminCreatedWithCapitalsCanSignIn(t *testing.T) {
	client := newClient(t)
	client.Command("cms:admin:create Owner@Example.com --password=secret-password").AssertSuccessful()
	client.WithoutRedirects().Post("/admin/login", url.Values{"email": {"Owner@Example.com"}, "password": {"secret-password"}}).
		AssertValid().AssertAuthenticated()
}

func insertUser(t *testing.T, client *laraveltest.Client, email string) {
	t.Helper()
	if err := db.Table("users").Insert(client.Context(), db.Values{"name": email, "email": email, "password": "x", "created_at": "2026-12-02 00:00:00", "updated_at": "2026-12-02 00:00:00"}); err != nil {
		t.Fatal(err)
	}
}

func TestSignOutEndsTheSessionACopiedCookieHolds(t *testing.T) {
	// The demo's session driver, not the tests' memory one.
	client := laraveltest.New(t, bootstrap.Options(),
		laraveltest.Env(map[string]string{
			"APP_ENV": "testing", "DATABASE_URL": "sqlite:storage/testing.sqlite", "APP_URL": "http://localhost",
			"CACHE_STORE": "memory", "SESSION_DRIVER": "database", "SESSION_COOKIE": "demo_session",
		}),
		laraveltest.RefreshDatabase,
	)
	adminUser(t, client, "owner@example.com")
	browser := client.WithoutRedirects()
	signedIn := browser.Post("/admin/login", url.Values{"email": {"owner@example.com"}, "password": {"secret-password"}}).AssertAuthenticated()
	stolen := sessionCookie(t, signedIn, "demo_session")
	before := client.NewBrowser().WithoutRedirects()
	before.SetCookie("demo_session", stolen)
	before.Get("/admin/cms/pages").AssertOK()
	browser.Post("/admin/logout", nil).AssertGuest()

	thief := client.NewBrowser().WithoutRedirects()
	thief.SetCookie("demo_session", stolen)
	thief.Get("/admin/cms/pages").AssertRedirect("/admin/login")
}

func TestTheDemoKeepsSessionsOnTheServer(t *testing.T) {
	// A cookie session outlives sign-out in a copied cookie; a stored one ends.
	env := config.NewEnv(map[string]string{})
	cfg := config.FromEnv(env)
	bootstrap.Options().Configure(cfg, env)
	if cfg.Session.Driver != "database" {
		t.Errorf("session driver %q, want database", cfg.Session.Driver)
	}
	env = config.NewEnv(map[string]string{"SESSION_DRIVER": "redis"})
	cfg = config.FromEnv(env)
	bootstrap.Options().Configure(cfg, env)
	if cfg.Session.Driver != "redis" {
		t.Errorf("session driver %q, want the host's redis", cfg.Session.Driver)
	}
}

// sessionCookie is the raw (encrypted) value res set for cookie name.
func sessionCookie(t *testing.T, res *webtest.Response, name string) string {
	t.Helper()
	for _, c := range (&http.Response{Header: res.Header}).Cookies() {
		if c.Name == name {
			v, _ := url.QueryUnescape(c.Value)

			return v
		}
	}
	t.Fatalf("no %s cookie", name)

	return ""
}

func TestSignInTakesTheProfileLocaleOverTheGuestsPick(t *testing.T) {
	client := newClient(t)
	adminUser(t, client, "owner@example.com")
	if _, err := db.Table("tbtop_user_profiles").WhereEq("user_id", user(t, client, "owner@example.com").ID).Update(client.Context(), db.Values{"locale": "uk"}); err != nil {
		t.Fatal(err)
	}
	browser := client.WithoutRedirects().WithSession(map[string]any{"tbtop.locale": "en"})
	browser.Post("/admin/login", url.Values{"email": {"owner@example.com"}, "password": {"secret-password"}}).
		AssertAuthenticated().AssertSessionHas("tbtop.locale", "uk")
}

func TestSignInWithoutAProfileLocaleDropsTheGuestsPick(t *testing.T) {
	client := newClient(t)
	adminUser(t, client, "owner@example.com")
	browser := client.WithoutRedirects().WithSession(map[string]any{"tbtop.locale": "uk"})
	browser.Post("/admin/login", url.Values{"email": {"owner@example.com"}, "password": {"secret-password"}}).
		AssertAuthenticated().AssertSessionMissing("tbtop.locale")
}
