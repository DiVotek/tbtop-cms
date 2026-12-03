package tests

import (
	"testing"

	"github.com/DiVotek/tbtop/packages/go/admin/admintest"
	"go.laravel.com/db"
)

// A block action saves the form outside Save, as PHP's PageEditBlockTabs: it
// never publishes or unpublishes (the stored status stays), and on a draft
// the form's rules do not block it. (On a published page they run first once
// the Go admin validates NeedForm actions, tbtop#496.)
func TestABlockActionKeepsTheStatusAndGatesOnlyAPublishedPage(t *testing.T) {
	client, panel := landingAdmin(t)
	edit := func() *admintest.Page { return panel.Page("cms/pages/{page}/edit", admintest.Params{"page": 1}) }
	blank := admintest.Bag{"name": map[string]any{"en": "", "uk": ""}}

	if _, err := db.Table("tbtop_pages").WhereEq("id", 1).Update(client.Context(), db.Values{"status": "draft"}); err != nil {
		t.Fatal(err)
	}
	edit().Form("pageEditor").Fill(admintest.Bag{"status": "published"}).Fill(blank).
		CallAction("addBlock_faq").AssertHasNoErrors().AssertNotified("Block added.")
	if status := column(t, client, "tbtop_pages", "status", "id", 1); status != "draft" {
		t.Errorf("a block action published the draft: status = %v", status)
	}
	content := column(t, client, "tbtop_pages", "content", "id", 1).([]any)
	if len(content) != 5 {
		t.Errorf("the block must be added: %v", content)
	}
}
