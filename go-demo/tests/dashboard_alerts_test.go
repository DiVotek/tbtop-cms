package tests

import (
	"strings"
	"testing"

	"go.laravel.com/db"
	"go.laravel.com/schema"
)

// A source of the dashboard's alerts whose table the host has not migrated
// is left out; the dashboard and the other alerts still render.
func TestTheDashboardAlertsSkipAMissingTable(t *testing.T) {
	client, panel := blogAdmin(t)
	insertSubmission(t, client, 10, `{"name":"Ada"}`, `["name"]`)
	if _, err := db.Table("tbtop_form_submissions").Update(client.Context(), db.Values{"status": "failed"}); err != nil {
		t.Fatal(err)
	}
	for _, table := range []string{"tbtop_telegram_links", "tbtop_not_found_hits"} {
		if err := schema.DropIfExists(client.Context(), table); err != nil {
			t.Fatal(err)
		}
	}

	body := panel.Page("dashboard").AssertOK().Response().Body
	if !strings.Contains(body, "Submissions not forwarded") {
		t.Error("the failed submissions alert is gone with the missing tables")
	}
}
