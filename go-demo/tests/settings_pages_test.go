package tests

import (
	"strings"
	"testing"

	"github.com/DiVotek/tbtop/packages/go/admin/admintest"
	"go.laravel.com/db"
	"go.laravel.com/laraveltest"

	"github.com/DiVotek/tbtop-cms/go/cms"
)

// lastAudit is the newest tbtop-cms activity on subject ("language#3").
func lastAudit(t *testing.T, client *laraveltest.Client, subject string) auditRow {
	t.Helper()
	rows := auditRows(t, client)
	for i := len(rows) - 1; i >= 0; i-- {
		if rows[i].subject() == subject {
			return rows[i]
		}
	}
	t.Fatalf("no activity on %s", subject)

	return auditRow{}
}

func createLanguage(panel *admintest.Panel, form admintest.Bag) *admintest.Result {
	return panel.Page("cms/languages").OpenAction("languageCreate").Fill(form).CallAction("languageCreateSave")
}

// A language is picked from the catalog (its native name and og:locale
// come with it), edited, made the default (the old default is unset and the
// change logged as default_changed), trashed, restored by picking it again
// and deleted for good; the observer's guards keep the modal open.
func TestLanguagesAreCreatedEditedAndDeleted(t *testing.T) {
	client, panel := landingAdmin(t)

	createLanguage(panel, admintest.Bag{"locale": "de", "is_admin_active": true, "is_frontend_active": true, "sort_order": 2}).
		AssertNotified("Language created").AssertTableRefreshed("languages")
	de := column(t, client, "tbtop_languages", "id", "locale", "de")
	if name := column(t, client, "tbtop_languages", "name", "id", de); name != "Deutsch" {
		t.Errorf("name = %v", name)
	}
	if og := column(t, client, "tbtop_languages", "og_locale", "id", de); og != "de_DE" {
		t.Errorf("og_locale = %v", og)
	}
	if e := lastAudit(t, client, "language#"+formatID(de)).event(); e != "created" {
		t.Errorf("logged %q", e)
	}
	createLanguage(panel, admintest.Bag{"locale": "fr", "is_frontend_active": true}).
		AssertHalted("Language 'fr' cannot be frontend-active without being admin-active.")
	// Off the catalog: the select refuses it before the save runs.
	createLanguage(panel, admintest.Bag{"locale": "xx"}).AssertHasErrors("locale")

	table := panel.Page("cms/languages").Table("languages").Fetch().AssertCountRecords(3)
	table.OpenRowAction("languageEdit", de).AssertFormData(admintest.Bag{
		"name": "Deutsch", "locale": "de", "og_locale": "de_DE", "is_default": false,
		"is_admin_active": true, "is_frontend_active": true, "sort_order": float64(2),
	})
	table.OpenRowAction("languageEdit", de).Fill(admintest.Bag{"og_locale": "german"}).CallAction("languageEditSave").
		AssertHalted("Use language_TERRITORY, e.g. en_US.")
	table.OpenRowAction("languageEdit", de).Fill(admintest.Bag{"name": "German", "is_default": true}).CallAction("languageEditSave").
		AssertModalClosed()
	if d := column(t, client, "tbtop_languages", "is_default", "locale", "en"); truthyValue(d) {
		t.Error("en is still the default")
	}
	changed := lastAudit(t, client, "language#"+formatID(de))
	if changed.event() != "default_changed" || changed.props()["context"].(map[string]any)["previous_locale"] != "en" {
		t.Errorf("logged %q %v", changed.event(), changed.props()["context"])
	}
	table.OpenRowAction("languageEdit", de).Fill(admintest.Bag{"is_default": false}).CallAction("languageEditSave").
		AssertHalted("Language 'de' is the only default and cannot be unset. Assign another default first.")
	table.OpenRowAction("languageDelete", de).CallAction("languageDeleteConfirm").AssertNotified("Default language 'de' cannot be deleted. Reassign default first.", "error")

	uk := column(t, client, "tbtop_languages", "id", "locale", "uk")
	table.OpenRowAction("languageDelete", uk).CallAction("languageDeleteConfirm").AssertNotified("Language deleted")
	panel.Page("cms/languages").Table("languages").Tab("deleted").Fetch().AssertCanSeeRecords(uk).AssertCountRecords(1)
	// Picked again, the trashed row comes back instead of a second insert.
	createLanguage(panel, admintest.Bag{"locale": "uk", "is_admin_active": true}).AssertNotified("Language created")
	if id := column(t, client, "tbtop_languages", "id", "locale", "uk"); formatID(id) != formatID(uk) {
		t.Errorf("uk came back as #%v, not #%v", id, uk)
	}
	if deleted := column(t, client, "tbtop_languages", "deleted_at", "id", uk); deleted != nil {
		t.Errorf("uk is still trashed: %v", deleted)
	}

	table.OpenRowAction("languageDelete", uk).CallAction("languageDeleteConfirm").AssertNotified("Language deleted")
	panel.Page("cms/languages").Table("languages").Tab("deleted").Fetch().
		CallRowAction("languageRestore", uk).AssertNotified("Language restored")
	table.OpenRowAction("languageDelete", uk).CallAction("languageDeleteConfirm").AssertNotified("Language deleted")
	panel.Page("cms/languages").Table("languages").Tab("deleted").Fetch().
		OpenRowAction("languageForceDelete", uk).CallAction("languageForceDeleteConfirm").AssertNotified("Language deleted permanently")
	if n, _ := db.Table("tbtop_languages").WhereEq("locale", "uk").Count(client.Context()); n != 0 {
		t.Error("uk was not deleted")
	}
	events := []string{}
	for _, r := range auditRows(t, client) {
		if r.subject() == "language#"+formatID(uk) {
			events = append(events, r.event())
		}
	}
	if got := strings.Join(events, ","); got != "deleted,restored,updated,deleted,restored,deleted,force_deleted" {
		t.Errorf("uk logged %s", got)
	}
}

func truthyValue(v any) bool {
	switch x := v.(type) {
	case bool:
		return x
	case int64:
		return x != 0
	case float64:
		return x != 0
	}

	return false
}

// The owner sees every user with their access, creates one (who gets
// access at once), edits them, revokes and grants again; nobody changes
// their own access, and the owner is never revoked.
func TestTheOwnerManagesUsers(t *testing.T) {
	client, panel := landingAdmin(t)
	owner := user(t, client, "admin@example.com").ID

	create := func(form admintest.Bag) *admintest.Result {
		return panel.Page("cms/users").OpenAction("userCreate").Fill(form).CallAction("userCreateSave")
	}
	create(admintest.Bag{"email": "ed@example.com", "password": "short"}).AssertHalted("The password must be at least 8 characters.")
	create(admintest.Bag{"email": "admin@example.com", "password": "long-enough"}).
		AssertHalted("A user with this email already exists. Use Grant access instead.")
	create(admintest.Bag{"email": "ed@example.com", "password": "long-enough"}).AssertNotified("User created")
	ed := user(t, client, "ed@example.com")
	if ed.Name != "ed@example.com" {
		t.Errorf("name = %q", ed.Name)
	}

	table := panel.Page("cms/users").Table("users").Fetch().AssertCountRecords(2)
	table.AssertCell(owner, "has_access", "Owner").AssertCell(ed.ID, "has_access", "Has access")
	table.CallRowAction("userRevoke", owner).AssertNotified("You cannot change your own access.", "error")

	table.OpenRowAction("userEdit", ed.ID).AssertFormData(admintest.Bag{"name": "ed@example.com", "email": "ed@example.com", "password": ""})
	table.OpenRowAction("userEdit", ed.ID).Fill(admintest.Bag{"name": "Ed", "email": "admin@example.com"}).CallAction("userEditSave").
		AssertHalted("Another user already uses this email address.")
	table.OpenRowAction("userEdit", ed.ID).Fill(admintest.Bag{"name": "Ed", "password": "new-password"}).CallAction("userEditSave").
		AssertNotified("User updated")
	if u := user(t, client, "ed@example.com"); u.Name != "Ed" {
		t.Errorf("name = %q", u.Name)
	}

	table.CallRowAction("userRevoke", ed.ID).AssertNotified("Access revoked")
	panel.Page("cms/users").Table("users").Fetch().AssertCell(ed.ID, "has_access", "No access")
	table.CallRowAction("userGrant", ed.ID).AssertNotified("Access granted")

	events := []string{}
	for _, r := range auditRows(t, client) {
		if r.subject() == "user#"+formatID(ed.ID) {
			events = append(events, r.event())
		}
	}
	if got := strings.Join(events, ","); got != "created,access_granted,updated,access_revoked,access_granted" {
		t.Errorf("logged %s", got)
	}
	if pw := lastAuditOf(t, client, "user#"+formatID(ed.ID), "updated").changes()["attributes"]["password"]; pw == nil {
		t.Error("the password change is not logged")
	}
}

func lastAuditOf(t *testing.T, client *laraveltest.Client, subject, event string) auditRow {
	t.Helper()
	rows := auditRows(t, client)
	for i := len(rows) - 1; i >= 0; i-- {
		if rows[i].subject() == subject && rows[i].event() == event {
			return rows[i]
		}
	}
	t.Fatalf("no %s on %s", event, subject)

	return auditRow{}
}

// An admin who is not the owner edits their own row and users without
// access, but neither revokes nor edits another admin, and never the owner.
func TestAnAdminWhoIsNotTheOwnerManagesOnlyNonAdmins(t *testing.T) {
	client, _ := landingAdmin(t)
	owner := user(t, client, "admin@example.com").ID
	second := adminUser(t, client, "second@example.com")
	third := adminUser(t, client, "third@example.com")
	panel := admintest.New(t, client.ActingAs(second).Client, "/admin")

	table := panel.Page("cms/users").Table("users").Fetch()
	table.CallRowAction("userRevoke", third.ID).AssertNotified("You can't change this user's access.", "error")
	table.OpenRowAction("userEdit", owner).AssertForbidden()
	table.OpenRowAction("userEdit", third.ID).AssertForbidden()
	table.OpenRowAction("userEdit", second.ID).AssertFormData(admintest.Bag{"name": "second@example.com", "email": "second@example.com", "password": ""})
	if ok, _ := cms.From(client.Context()).IsAdmin(client.Context(), formatID(third.ID)); !ok {
		t.Error("third lost access")
	}
}

// With Config.Roles on, Users needs the users ability, and revoking
// another admin needs AbilityAdmins on top.
func TestTheAdminsAbilityLetsAnAdminRevokeOthers(t *testing.T) {
	editorAdmin(t, cms.AbilityPages).Page("cms/users").AssertForbidden()

	client := editorClient(t, cms.AbilityUsers, cms.AbilityAdmins)
	other := adminUser(t, client, "other@example.com")
	admintest.New(t, client.Client, "/admin").Page("cms/users").Table("users").Fetch().
		CallRowAction("userRevoke", other.ID).AssertNotified("Access revoked")
}

// Site health lists every check by id with its status.
func TestSiteHealthListsTheChecks(t *testing.T) {
	_, panel := landingAdmin(t)
	table := panel.Page("cms/site-health").AssertOK().Table("siteHealth").Fetch()
	rows := table.Rows()
	if len(rows) < 10 {
		t.Fatalf("%d checks", len(rows))
	}
	for _, row := range rows {
		if s := row["status"]; s != "OK" && s != "Warning" && s != "Error" {
			t.Errorf("status %v", s)
		}
	}
}

// The SEO report runs the audit on load and keeps today's snapshot;
// cms:seo:snapshot writes the same row.
func TestTheSeoReportAuditsLivePagesAndKeepsASnapshot(t *testing.T) {
	client, panel := landingAdmin(t)
	ctx := client.Context()
	if _, err := db.Table("tbtop_pages").WhereEq("id", 1).Update(ctx, db.Values{"is_indexable": false}); err != nil {
		t.Fatal(err)
	}
	issues, scanned, err := cms.From(ctx).SeoAudit(ctx, "en")
	if err != nil {
		t.Fatal(err)
	}
	keys := map[string]bool{}
	for _, i := range issues {
		keys[i.Key] = true
	}
	if !keys["noindex"] || !keys["missing_og_image"] || scanned == 0 {
		t.Errorf("scanned %d, found %v", scanned, keys)
	}

	body := panel.Page("cms/seo-report").AssertOK().Response().Body
	for _, want := range []string{"Noindex", "seo-report-history", "Pages scanned"} {
		if !strings.Contains(body, want) {
			t.Errorf("the report lacks %q", want)
		}
	}
	if n, _ := db.Table("tbtop_seo_audit_snapshots").Count(ctx); n != 1 {
		t.Errorf("%d snapshots", n)
	}
	client.Command("cms:seo:snapshot").AssertSuccessful()
	if n, _ := db.Table("tbtop_seo_audit_snapshots").Count(ctx); n != 1 {
		t.Errorf("%d snapshots after the command", n)
	}
	if warns := column(t, client, "tbtop_seo_audit_snapshots", "warn_count"); warns == nil {
		t.Error("no warn count")
	}
}

// Settings → Identity edits seo.identity.*: a local business needs its
// street and city in the default locale; a saved value shows on reload.
func TestTheIdentitySettingsPage(t *testing.T) {
	client, panel := blogAdmin(t)
	form := func() *admintest.Form { return panel.Page("cms/identity-settings").Form("identitySettings") }
	form().Fill(admintest.Bag{"identity_type": "local_business"}).Submit().AssertHasErrors("identity_street.en", "identity_locality.en")
	form().Fill(admintest.Bag{"identity_type": "organization", "identity_legal_name": "Divotek LLC", "identity_country": "UA"}).
		Submit().AssertHasNoErrors()
	if got := column(t, client, "tbtop_settings", "value", "key", "seo.identity.legal_name"); got != "Divotek LLC" {
		t.Errorf("seo.identity.legal_name = %v", got)
	}
}
