package tests

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/httpclienttest"
	"go.laravel.com/laraveltest"

	"github.com/DiVotek/tbtop-cms/go/cms"
	"github.com/DiVotek/tbtop/packages/go/admin/admintest"
)

// auditRow is one tbtop-cms activity as the audit log reads it.
type auditRow struct {
	ID               int64   `db:"id"`
	LogName          *string `db:"log_name"`
	Description      string  `db:"description"`
	SubjectType      *string `db:"subject_type"`
	SubjectID        *string `db:"subject_id"`
	Event            *string `db:"event"`
	CauserID         *string `db:"causer_id"`
	AttributeChanges *string `db:"attribute_changes"`
	Properties       *string `db:"properties"`
}

func (r auditRow) event() string { return deref(r.Event) }

func (r auditRow) subject() string { return deref(r.SubjectType) + "#" + deref(r.SubjectID) }

func (r auditRow) changes() map[string]map[string]any {
	out := map[string]map[string]any{}
	if r.AttributeChanges != nil {
		_ = json.Unmarshal([]byte(*r.AttributeChanges), &out)
	}

	return out
}

func (r auditRow) props() map[string]any {
	out := map[string]any{}
	if r.Properties != nil {
		_ = json.Unmarshal([]byte(*r.Properties), &out)
	}

	return out
}

func deref(s *string) string {
	if s == nil {
		return ""
	}

	return *s
}

func auditRows(t *testing.T, client *laraveltest.Client) []auditRow {
	t.Helper()
	rows, err := db.Table("activity_log").WhereEq("log_name", "tbtop-cms").OrderBy("id").Get[auditRow](client.Context())
	if err != nil {
		t.Fatal(err)
	}

	return rows
}

// An admin's page writes are logged: the save with the changed columns (a
// marker column named, its values left out), a status change as published,
// the trash, the restore and the permanent delete; the seed wrote nothing.
func TestAnAdminsPageWritesAreAudited(t *testing.T) {
	client, panel := blogAdmin(t)
	if rows := pageRows(t, client); len(rows) != 0 {
		t.Fatalf("the seed was audited: %v", rows)
	}
	admin := formatID(user(t, client, "admin@example.com").ID)

	pageEditor(panel, 13).Form("pageEditor").Fill(admintest.Bag{
		"name": map[string]any{"en": "Draft renamed", "uk": "Чернетка"}, "seo_title": map[string]any{"en": "SEO"},
	}).Submit().AssertHasNoErrors()
	pageEditor(panel, 13).Form("pageEditor").Fill(admintest.Bag{"status": "published"}).Submit().AssertHasNoErrors()
	pageEditor(panel, 13).Form("pageEditor").Fill(admintest.Bag{"status": "published"}).Submit().AssertHasNoErrors()

	rows := pageRows(t, client)
	if len(rows) != 2 {
		t.Fatalf("entries = %d, want the rename and the publish (a save that changes nothing logs nothing)", len(rows))
	}
	renamed := rows[0]
	if renamed.event() != "updated" || renamed.subject() != "page#13" || deref(renamed.CauserID) != admin ||
		renamed.Description != "tbtop-cms.audit.events.updated" {
		t.Errorf("rename = %+v", renamed)
	}
	if got := renamed.changes()["attributes"]["name"].(map[string]any)["en"]; got != "Draft renamed" {
		t.Errorf("rename changes = %v", renamed.changes())
	}
	props := renamed.props()
	if props["subject_label"] != "Draft renamed" || !contains(props["changed_fields"], "name") || !contains(props["changed_fields"], "seo") {
		t.Errorf("rename properties = %v", props)
	}
	if _, ok := renamed.changes()["attributes"]["seo"]; ok {
		t.Errorf("a marker column's value is logged: %v", renamed.changes())
	}
	if rows[1].event() != "published" || rows[1].changes()["attributes"]["status"] != "published" || rows[1].changes()["old"]["status"] != "draft" {
		t.Errorf("publish = %+v %v", rows[1], rows[1].changes())
	}

	pageEditor(panel, 14).CallAction("pageEditDelete").AssertHasNoErrors()
	table := panel.Page("cms/pages").Table("cms_pages").Tab("deleted")
	table.CallRowAction("pageRestore", 14).AssertNotified("Page restored")
	pageEditor(panel, 14).CallAction("pageEditDelete").AssertHasNoErrors()
	table.OpenRowAction("pageForceDelete", 14).CallAction("pageForceDeleteConfirm").AssertNotified("Page deleted permanently")
	var events []string
	for _, r := range pageRows(t, client)[2:] {
		events = append(events, r.event()+" "+r.subject())
	}
	if want := `["deleted page#14","restored page#14","deleted page#14","force_deleted page#14"]`; asJSON(events) != want {
		t.Errorf("events = %v, want %s", events, want)
	}
}

// An API token's writes are logged as its user's.
func TestAnAPITokensPageWritesAreAudited(t *testing.T) {
	client := blogClient(t)
	as := client.WithToken(goldenToken)
	status(t, as.PatchJSON(api+"/pages/13", map[string]any{
		"translations": map[string]any{"uk": map[string]any{"name": "Чернетка"}},
	}), 200)
	status(t, as.PostJSON(api+"/pages/13/publish", nil), 200)
	created := status(t, as.PostJSON(api+"/pages", map[string]any{
		"parent_id": 10, "translations": map[string]any{"en": map[string]any{"name": "Press release"}},
	}), 201)

	rows := pageRows(t, client)
	if len(rows) != 3 || rows[0].event() != "updated" || rows[1].event() != "published" || rows[2].event() != "created" ||
		rows[2].subject() != "page#"+formatID(created["id"]) || deref(rows[0].CauserID) != "1" {
		t.Errorf("entries = %+v", rows)
	}
}

func contains(list any, want string) bool {
	for _, v := range list.([]any) {
		if v == want {
			return true
		}
	}

	return false
}

func formatID(v any) string {
	b, _ := json.Marshal(v)

	return string(b)
}

// pageRows are the audited page writes, in order.
func pageRows(t *testing.T, client *laraveltest.Client) []auditRow {
	t.Helper()
	out := []auditRow{}
	for _, r := range auditRows(t, client) {
		if deref(r.SubjectType) == "page" {
			out = append(out, r)
		}
	}

	return out
}

// eventsOf lists the audited events of subject type typ, in order.
func eventsOf(rows []auditRow, typ string) []string {
	out := []string{}
	for _, r := range rows {
		if deref(r.SubjectType) == typ {
			out = append(out, r.event())
		}
	}

	return out
}

// The inbox, the 404 log and the settings are audited: a lead's status, a
// deleted submission, an ignored and a deleted hit, a changed setting (a
// secret's value redacted) and the admin's own profile, after the seed's grant.
func TestTheAdminsOtherWritesAreAudited(t *testing.T) {
	client, panel := blogAdmin(t)
	insertSubmission(t, client, nil, `{"email":"ada@example.test"}`, `["email"]`)
	insertSubmission(t, client, nil, `{"phone":"555"}`, `["phone"]`)
	inbox := panel.Page("cms/submissions").Table("cms_submissions")
	inbox.CallBulkAction("markProcessedSelected", []any{1}).AssertHasNoErrors()
	inbox.CallBulkAction("deleteSelected", []any{2}).AssertHasNoErrors()

	insertHit(t, client, "en", "gone", 2)
	insertHit(t, client, "en", "spam", 1)
	hits := func() *admintest.Table { return panel.Page("cms/not-found").Table("cms_not_found") }
	hits().CallRowAction("notFoundIgnore", 1).AssertHasNoErrors()
	hits().CallBulkAction("notFoundBulkDelete", []any{2}).AssertHasNoErrors()

	httpclienttest.New(client).PreventStrayRequests().
		Respond("https://api.telegram.org/*", httpclienttest.JSON(map[string]any{"ok": true}))
	saveNotificationSettings(panel, admintest.Bag{"telegram_bot_token": "123:secret"})
	panel.Page("profile").Form("profile").Fill(admintest.Bag{"display_name": "Ada"}).Submit().AssertHasNoErrors()
	panel.Page("profile").Form("password").Fill(admintest.Bag{
		"current_password": "secret-password", "password": "new-password", "password_confirmation": "new-password",
	}).Submit().AssertHasNoErrors()

	rows := auditRows(t, client)
	for typ, want := range map[string][]string{
		"submission": {"status_changed", "deleted"},
		"not_found":  {"ignored", "deleted"},
		"user":       {"access_granted", "profile_updated", "password_changed"},
	} {
		if got := eventsOf(rows, typ); !slices.Equal(got, want) {
			t.Errorf("%s events = %v, want %v", typ, got, want)
		}
	}
	for _, r := range rows {
		if deref(r.SubjectType) == "setting" && deref(r.SubjectID) == "notifications.telegram.bot_token" {
			if v := r.changes()["attributes"]["value"]; v == "123:secret" || v == nil {
				t.Errorf("the secret is logged as %v", v)
			}
			return
		}
	}
	t.Errorf("the secret setting was not logged: %v", eventsOf(rows, "setting"))
}

// A grant and a revoke from the console are logged with nobody acting.
func TestAdminAccessChangesAreAudited(t *testing.T) {
	client := newClient(t)
	client.Command("cms:admin:create owner@example.com --password=secret-password").AssertSuccessful()
	client.Command("cms:admin:create editor@example.com").AssertSuccessful()
	client.Command("cms:admin:revoke editor@example.com").AssertSuccessful()
	rows := auditRows(t, client)
	if got := eventsOf(rows, "user"); !slices.Equal(got, []string{"access_granted", "access_granted", "access_revoked"}) {
		t.Fatalf("user events = %v", got)
	}
	if rows[0].changes()["attributes"]["is_owner"] != true || rows[0].props()["context"].(map[string]any)["source"] != "console" {
		t.Errorf("the owner's grant = %v %v", rows[0].changes(), rows[0].props())
	}
}

// The audit log lists the activity newest first with its author, subject and
// changed fields, filters it, and opens one activity's before and after.
func TestTheAuditLogListsAndOpensActivity(t *testing.T) {
	client, panel := blogAdmin(t)
	pageEditor(panel, 13).Form("pageEditor").Fill(admintest.Bag{"name": map[string]any{"en": "Draft renamed"}}).Submit().AssertHasNoErrors()
	insertHit(t, client, "en", "gone", 2)
	panel.Page("cms/not-found").Table("cms_not_found").CallRowAction("notFoundIgnore", 1).AssertHasNoErrors()
	rows := pageRows(t, client)
	if len(rows) != 1 {
		t.Fatalf("page entries = %d", len(rows))
	}
	id := rows[0].ID

	log := func() *admintest.Table { return panel.Page("cms/audit-log").AssertOK().Table("cms_audit") }
	log().Fetch().AssertCell(id, "event", "Updated").AssertCell(id, "subject_type", "Page").
		AssertCell(id, "subject", "Draft renamed").AssertCell(id, "changes", "name").AssertCell(id, "author", "admin@example.com")
	log().Filter("subject_type", "page").Fetch().AssertCountRecords(1)
	log().Filter("event", "ignored").Fetch().AssertCountRecords(1)
	log().Filter("subject_id", "13").Fetch().AssertCountRecords(1)

	body := panel.Page("cms/audit-log/{activity}", admintest.Params{"activity": id}).AssertOK().Response().Body
	for _, want := range []string{`"Before"`, `"After"`, `"Draft renamed"`, `"Updated"`} {
		if !strings.Contains(body, want) {
			t.Errorf("the activity page lacks %s", want)
		}
	}
	panel.Page("cms/audit-log/{activity}", admintest.Params{"activity": 999}).AssertStatus(404)
}

// A host's own record type is logged through cms.Audit beside the cms's
// entries, named and filtered by its AuditType; nobody signed in logs nothing.
func TestAHostLogsItsOwnRecords(t *testing.T) {
	client := newClientOn(t, "storage/testing.sqlite", func(c *cms.Config) {
		c.AuditTypes = []cms.AuditType{{
			Key: "invoice", Events: []string{"sent"},
			Label:      func(string) string { return "Invoice" },
			EventLabel: func(event, _ string) string { return map[string]string{"sent": "Sent"}[event] },
		}}
	})
	entry := cms.AuditEntry{
		Type: "invoice", ID: "inv-1", Event: "sent", Label: "Invoice 2026-041",
		Old: map[string]any{"status": "draft"}, New: map[string]any{"status": "sent"}, Context: map[string]any{"to": "ada@example.test"},
	}
	if err := cms.Audit(client.Context(), entry); err != nil {
		t.Fatal(err)
	}
	if rows := auditRows(t, client); len(rows) != 0 {
		t.Fatalf("logged with nobody signed in: %+v", rows)
	}
	staff := client.ActingAs(adminUser(t, client, "admin@example.com"))
	if err := cms.Audit(staff.Context(), entry); err != nil {
		t.Fatal(err)
	}
	rows := slices.DeleteFunc(auditRows(t, client), func(r auditRow) bool { return deref(r.SubjectType) != "invoice" })
	if len(rows) != 1 || rows[0].subject() != "invoice#inv-1" || rows[0].changes()["old"]["status"] != "draft" || rows[0].props()["context"].(map[string]any)["to"] != "ada@example.test" {
		t.Fatalf("rows = %+v", rows)
	}
	panel := admintest.New(t, staff.Client, "/admin")
	panel.Page("cms/audit-log").AssertOK().Table("cms_audit").Filter("subject_type", "invoice").Filter("event", "sent").Fetch().
		AssertCountRecords(1).AssertCell(rows[0].ID, "subject_type", "Invoice").AssertCell(rows[0].ID, "event", "Sent").
		AssertCell(rows[0].ID, "subject", "Invoice 2026-041").AssertCell(rows[0].ID, "changes", "status")
	defer func() {
		if r := recover(); r == nil || !strings.Contains(asString(r), "audit type [page] is registered twice") {
			t.Errorf("a type the cms has: %v", r)
		}
	}()
	cms.New(cms.Config{PageTypes: cms.DefaultPageTypes(), SchemaTypes: cms.DefaultSchemaTypes(), AuditTypes: []cms.AuditType{{Key: "page"}}})
}

// cms:audit:prune drops the cms's entries older than the retention and keeps
// the rest, another log's too.
func TestAuditPruneDropsOldEntries(t *testing.T) {
	client := newClientOn(t, "storage/testing.sqlite", func(c *cms.Config) { c.AuditRetentionDays = 30 })
	exec(t, client, func() error {
		for _, row := range []db.Values{
			{"log_name": "tbtop-cms", "description": "old", "created_at": "2000-01-01 00:00:00", "updated_at": "2000-01-01 00:00:00"},
			{"log_name": "tbtop-cms", "description": "recent", "created_at": time.Now().UTC().Format(time.DateTime), "updated_at": time.Now().UTC().Format(time.DateTime)},
			{"log_name": "host", "description": "other", "created_at": "2000-01-01 00:00:00", "updated_at": "2000-01-01 00:00:00"},
		} {
			if err := db.Table("activity_log").Insert(client.Context(), row); err != nil {
				return err
			}
		}

		return nil
	})
	client.Command("cms:audit:prune").AssertSuccessful().AssertErrorOutputContains("Deleted 1 audit-log entry older than 30 days.")
	left, err := db.Table("activity_log").OrderBy("id").Pluck[string](client.Context(), "description")
	if err != nil || !slices.Equal(left, []string{"recent", "other"}) {
		t.Errorf("left = %v (%v), want recent and other", left, err)
	}
}
