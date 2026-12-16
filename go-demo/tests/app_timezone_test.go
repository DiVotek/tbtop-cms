package tests

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"demo/bootstrap"
	"go.laravel.com/db"
	"go.laravel.com/laraveltest"
	"go.laravel.com/mailtest"

	"github.com/DiVotek/tbtop/packages/go/admin/admintest"
)

// kyivAdmin is the blog behind the admin panel of an app in Europe/Kyiv
// (APP_TIMEZONE, Laravel's app.timezone).
func kyivAdmin(t *testing.T) (*laraveltest.Client, *admintest.Panel) {
	t.Helper()
	client := newTestClient(t, bootstrap.OptionsWith(nil, nil),
		testEnv(t, "DATABASE_URL", "sqlite:storage/testing.sqlite", "APP_TIMEZONE", "Europe/Kyiv"),
		laraveltest.RefreshDatabase,
	)
	seedScenario(t, client, "blog")
	client = client.ActingAs(adminUser(t, client, "admin@example.com"))

	return client, admintest.New(t, client.Client, "/admin")
}

// Staff read a submission's time in the app's zone, as the admin shows it:
// the mail and the inbox say 11:23 for a request sent at 09:23 UTC in Kyiv's
// winter.
func TestASubmissionTimeIsInTheAppTimezone(t *testing.T) {
	client, panel := kyivAdmin(t)
	mails := mailtest.New(client)
	saveNotificationSettings(panel, admintest.Bag{
		"channels_form_submission": []any{"mail"},
		"mail_recipients":          []any{extraAddress("ops@example.test", "form.submission")},
	})
	client.TravelTo(time.Date(2026, 12, 9, 9, 23, 0, 0, time.UTC))
	client.Post(contactForm, ada)

	emails := mailsTo(mails, "ops@example.test")
	if len(emails) != 1 || !strings.Contains(emails[0].HTML, "Dec 9, 2026 11:23") {
		t.Errorf("mails = %+v, want the time in Europe/Kyiv", emails)
	}
	body := panel.Page("cms/submissions/{submission}", admintest.Params{"submission": 1}).AssertOK().Response().Body
	if !strings.Contains(body, "2026-12-09 11:23") {
		t.Errorf("the submission page lacks the Kyiv time: %s", truncate(body))
	}
}

// The audit log shows when an activity happened in the app's zone.
func TestAnActivityTimeIsInTheAppTimezone(t *testing.T) {
	client, panel := kyivAdmin(t)
	pageEditor(panel, 13).Form("pageEditor").Fill(admintest.Bag{"name": map[string]any{"en": "Draft renamed"}}).Submit().AssertHasNoErrors()
	id := pageRows(t, client)[0].ID
	if _, err := db.Table("activity_log").WhereEq("id", id).Update(client.Context(), db.Values{"created_at": time.Date(2026, 12, 9, 22, 30, 5, 0, time.UTC)}); err != nil {
		t.Fatal(err)
	}

	body := panel.Page("cms/audit-log/{activity}", admintest.Params{"activity": id}).AssertOK().Response().Body
	if !strings.Contains(body, "10.12.2026 00:30:05") {
		t.Errorf("the activity page lacks the Kyiv time: %s", truncate(body))
	}
}

// The dashboard counts submissions by the app's day: one sent at 00:30 in
// Kyiv is today's, though it is still yesterday in UTC.
func TestTheDashboardCountsSubmissionsByTheAppDay(t *testing.T) {
	client, _ := kyivAdmin(t)
	client.TravelTo(time.Date(2026, 12, 9, 22, 30, 0, 0, time.UTC))
	client.Post(contactForm, ada)

	res := client.GetJSON("/admin/dashboard/data/submissions-daily?period=7").AssertOK()
	var data struct{ Data []map[string]any }
	if err := json.Unmarshal([]byte(res.Body), &data); err != nil {
		t.Fatal(err)
	}
	rows := data.Data
	if len(rows) == 0 {
		t.Fatalf("chart = %s", truncate(res.Body))
	}
	last := rows[len(rows)-1]
	if last["date"] != "2026-12-10" || last["value"] != 1.0 {
		t.Errorf("today's point = %v, want 2026-12-10 with the submission", last)
	}
}

// An SEO snapshot is dated by the app's day.
func TestAnSeoSnapshotIsDatedByTheAppDay(t *testing.T) {
	client, _ := kyivAdmin(t)
	client.TravelTo(time.Date(2026, 12, 9, 22, 30, 0, 0, time.UTC))
	client.Command("cms:seo:snapshot").AssertSuccessful()

	if got := column(t, client, "tbtop_seo_audit_snapshots", "captured_on", "id", 1); !strings.HasPrefix(asText(got), "2026-12-10") {
		t.Errorf("captured_on = %v, want 2026-12-10", got)
	}
}

func asText(v any) string {
	if at, ok := v.(time.Time); ok {
		return at.Format(time.DateOnly)
	}
	s, _ := v.(string)

	return s
}
