package tests

import (
	"net/url"
	"testing"

	"go.laravel.com/db"
	"go.laravel.com/laraveltest"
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

func TestSignInIsRateLimited(t *testing.T) {
	client := newClient(t).WithoutRedirects()
	for range 5 {
		client.Post("/admin/login", url.Values{"email": {"a@example.com"}, "password": {"wrong"}}).AssertStatus(302)
	}
	client.Post("/admin/login", url.Values{"email": {"a@example.com"}, "password": {"wrong"}}).AssertStatus(429)
}

func insertUser(t *testing.T, client *laraveltest.Client, email string) {
	t.Helper()
	if err := db.Table("users").Insert(client.Context(), db.Values{"name": email, "email": email, "password": "x", "created_at": "2026-12-02 00:00:00", "updated_at": "2026-12-02 00:00:00"}); err != nil {
		t.Fatal(err)
	}
}
