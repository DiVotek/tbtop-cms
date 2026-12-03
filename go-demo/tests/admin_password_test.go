package tests

import (
	"net/url"
	"testing"

	"go.laravel.com/laraveltest"
)

func TestCreateForAnExistingUserSaysThePasswordIsUnchanged(t *testing.T) {
	client := newClient(t)
	adminUser(t, client, "owner@example.com")

	client.Command("cms:admin:create owner@example.com").AssertSuccessful().
		AssertErrorOutputContains("owner@example.com already exists: the password and the name are unchanged.").
		AssertErrorOutputContains("cms:admin:password owner@example.com").
		AssertErrorOutputMissing("Generated password")
	client.Command("cms:admin:create owner@example.com --password=another-password").AssertSuccessful().
		AssertErrorOutputContains("--password was ignored.")
	client.WithoutRedirects().Post("/admin/login", url.Values{"email": {"owner@example.com"}, "password": {"secret-password"}}).
		AssertValid().AssertAuthenticated()
}

func TestPasswordSetsTheTypedPasswordAndEndsEverySession(t *testing.T) {
	client := newClient(t)
	adminUser(t, client, "owner@example.com")
	browser := client.WithoutRedirects()
	browser.Post("/admin/login", url.Values{"email": {"owner@example.com"}, "password": {"secret-password"}}).AssertAuthenticated()
	browser.Get("/admin/cms/pages").AssertOK()

	client.Command("cms:admin:password owner@example.com", laraveltest.Answer("New password", "brand-new-password")).
		AssertSuccessful().AssertErrorOutputContains("Changed the password of owner@example.com").
		AssertErrorOutputMissing("Generated password")

	browser.Get("/admin/cms/pages").AssertRedirect("/admin/login")
	client.NewBrowser().WithoutRedirects().Post("/admin/login", url.Values{"email": {"owner@example.com"}, "password": {"secret-password"}}).
		AssertInvalidMessage("email", "These credentials do not match our records.")
	client.NewBrowser().WithoutRedirects().Post("/admin/login", url.Values{"email": {"owner@example.com"}, "password": {"brand-new-password"}}).
		AssertAuthenticated()
}

func TestPasswordGeneratesOneWhenNobodyTypes(t *testing.T) {
	client := newClient(t)
	adminUser(t, client, "owner@example.com")

	client.Command("cms:admin:password owner@example.com").AssertSuccessful().AssertErrorOutputContains("Generated password: ")
	client.WithoutRedirects().Post("/admin/login", url.Values{"email": {"owner@example.com"}, "password": {"secret-password"}}).
		AssertInvalidMessage("email", "These credentials do not match our records.")
}

func TestPasswordRefusesAMissingUserAndAShortPassword(t *testing.T) {
	client := newClient(t)
	client.Command("cms:admin:password nobody@example.com").AssertExitCode(1).
		AssertErrorOutputContains("No user found for nobody@example.com.")

	adminUser(t, client, "owner@example.com")
	client.Command("cms:admin:password owner@example.com", laraveltest.Answer("New password", "short")).
		AssertFailed().AssertErrorOutputContains("The password must be at least 8 characters.")
	client.WithoutRedirects().Post("/admin/login", url.Values{"email": {"owner@example.com"}, "password": {"secret-password"}}).
		AssertAuthenticated()
}
