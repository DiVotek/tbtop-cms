package tests

import (
	"testing"

	"github.com/DiVotek/tbtop/packages/go/admin/admintest"
)

// A row the site skips gets no tab: Problem blocks lists it, and deleting it
// there saves the rest of the form with it.
func TestAProblemBlockIsListedAndDeleted(t *testing.T) {
	client, panel := landingAdmin(t)
	content := column(t, client, "tbtop_pages", "content", "id", 1).([]any)
	gallery := content[3].(map[string]any)["id"].(string)
	edit := func() *admintest.Page { return panel.Page("cms/pages/{page}/edit", admintest.Params{"page": 1}) }
	edit().AssertActionVisible("pageProblemBlocks")

	edit().Form("pageEditor").Fill(admintest.Bag{"block_" + hero + "_title": map[string]any{"en": "Kept", "uk": "Так"}}).
		CallAction("pageProblemDelete_" + gallery).AssertNotified("Row deleted").AssertRedirect()
	content = column(t, client, "tbtop_pages", "content", "id", 1).([]any)
	if len(content) != 3 {
		t.Fatalf("the problem row must be gone: %v", content)
	}
	if title := content[0].(map[string]any)["data"].(map[string]any)["title"].(map[string]any)["en"]; title != "Kept" {
		t.Errorf("the form's edits must be saved with the delete: title = %v", title)
	}
	edit().AssertActionHidden("pageProblemBlocks")
}
