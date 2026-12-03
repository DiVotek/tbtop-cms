package tests

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/DiVotek/tbtop/packages/go/admin"
	"github.com/DiVotek/tbtop/packages/go/admin/admintest"
	"go.laravel.com/db"
	"go.laravel.com/laraveltest"

	"github.com/DiVotek/tbtop-cms/go/cms"

	"demo/bootstrap"
)

// staffOnly is a host's Config.IsAdmin: every user at staff.test.
func staffOnly(ctx context.Context, userID string) (bool, error) {
	email, err := db.Table("users").WhereEq("id", userID).Value[string](ctx, "email")

	return strings.HasSuffix(email, "@staff.test"), err
}

// managedClient is the blog with its forms, Config.IsAdmin deciding access,
// and three users: the owner (cms:admin:create, a profile row), a staff
// member without a profile row and a customer.
func managedClient(t *testing.T) *laraveltest.Client {
	t.Helper()
	client := laraveltest.New(t,
		bootstrap.OptionsWith(func(c *cms.Config) { c.IsAdmin = staffOnly }, func(*admin.Panel) {}),
		laraveltest.Env(map[string]string{
			"APP_ENV": "testing", "DATABASE_URL": "sqlite:storage/testing.sqlite", "APP_URL": "http://localhost",
			"APP_DEBUG": "false", "CACHE_STORE": "memory", "SESSION_DRIVER": "memory",
		}),
		laraveltest.RefreshDatabase,
	)
	var input goldenInput
	readJSON(t, fixtures+"/blog/input.json", &input)
	now, _ := time.Parse(time.RFC3339, input.Now)
	client.TravelTo(now)
	seed(t, client, input)
	// The blog seeds a profile row; the owner here is the first admin made.
	if _, err := db.Table("tbtop_user_profiles").Delete(client.Context()); err != nil {
		t.Fatal(err)
	}
	client.Command("cms:admin:create owner@staff.test --password=secret-password").AssertSuccessful()
	for _, email := range []string{"ann@staff.test", "cust@example.com"} {
		if err := db.Table("users").Insert(client.Context(), db.Values{"name": email, "email": email, "password": "x", "created_at": time.Now(), "updated_at": time.Now()}); err != nil {
			t.Fatal(err)
		}
	}

	return client
}

// With Config.IsAdmin the host decides: a staff member without a profile
// row enters the admin, a customer with none gets 403.
func TestConfigIsAdminDecidesWhoEntersTheAdmin(t *testing.T) {
	client := managedClient(t)
	admintest.New(t, client.ActingAs(user(t, client, "ann@staff.test")).Client, "/admin").Page("dashboard").AssertOK()
	admintest.New(t, client.ActingAs(user(t, client, "cust@example.com")).Client, "/admin").Page("dashboard").AssertForbidden()
	if ok, _ := cms.From(client.Context()).IsAdmin(client.Context(), formatID(user(t, client, "cust@example.com").ID)); ok {
		t.Error("IsAdmin let the customer in")
	}
}

// Users shows every user as managed by the application, and grant and
// revoke are refused on the server too.
func TestUsersAreManagedByTheApplication(t *testing.T) {
	client := managedClient(t)
	owner := client.ActingAs(user(t, client, "owner@staff.test"))
	ann, cust := user(t, client, "ann@staff.test").ID, user(t, client, "cust@example.com").ID
	table := admintest.New(t, owner.Client, "/admin").Page("cms/users").Table("users").Fetch()
	table.AssertCell(ann, "has_access", "Managed by application").AssertCell(cust, "has_access", "Managed by application")
	table.CallRowAction("userGrant", cust).AssertNotified("CMS access is managed by the application.", "error")
	table.CallRowAction("userRevoke", ann).AssertNotified("CMS access is managed by the application.", "error")
	if n, _ := db.Table("tbtop_user_profiles").Count(client.Context()); n != 1 {
		t.Errorf("%d profile rows", n)
	}
	// Ann is an admin by the host's rule, so only the owner edits her.
	staff := admintest.New(t, client.ActingAs(user(t, client, "ann@staff.test")).Client, "/admin")
	staff.Page("cms/users").Table("users").Fetch().OpenRowAction("userEdit", cust).AssertFormData(admintest.Bag{
		"name": "cust@example.com", "email": "cust@example.com", "password": "",
	})
	table.OpenRowAction("userEdit", ann).AssertFormData(admintest.Bag{"name": "ann@staff.test", "email": "ann@staff.test", "password": ""})
}

// A staff member's first profile save creates their profile row (PHP
// CurrentAdmin::profile()->save()), which does not make them the owner.
func TestTheProfileOfAManagedAdminIsCreatedOnSave(t *testing.T) {
	client := managedClient(t)
	ann := user(t, client, "ann@staff.test")
	panel := admintest.New(t, client.ActingAs(ann).Client, "/admin")
	panel.Page("profile").AssertOK().Form("profile").Fill(admintest.Bag{"display_name": "Ann"}).Submit().AssertHasNoErrors()
	if got := column(t, client, "tbtop_user_profiles", "display_name", "user_id", ann.ID); got != "Ann" {
		t.Errorf("display_name = %v", got)
	}
	if owner := column(t, client, "tbtop_user_profiles", "is_owner", "user_id", ann.ID); truthyValue(owner) {
		t.Error("the new profile is the owner")
	}
}

// The bell rings for every user Config.IsAdmin lets in, profile row or not.
func TestTheBellRingsForEveryManagedAdmin(t *testing.T) {
	client := managedClient(t)
	addBlocks(t, client, 1)
	client.Post(contactForm, ada)
	ids, err := db.Table("notifications").OrderBy("notifiable_id").Pluck[string](client.Context(), "notifiable_id")
	if err != nil {
		t.Fatal(err)
	}
	want := []string{formatID(user(t, client, "owner@staff.test").ID), formatID(user(t, client, "ann@staff.test").ID)}
	if strings.Join(ids, ",") != strings.Join(want, ",") {
		t.Errorf("rang for %v, want %v", ids, want)
	}
}
