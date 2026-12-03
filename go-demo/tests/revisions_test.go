package tests

import (
	"context"
	"fmt"
	"testing"

	"github.com/DiVotek/tbtop/packages/go/admin/admintest"
	"go.laravel.com/db"
)

func revisionCount(t *testing.T, client interface{ Context() context.Context }, pageID int) int {
	t.Helper()
	n, err := db.Table("tbtop_page_revisions").WhereEq("page_id", pageID).Count(client.Context())
	if err != nil {
		t.Fatal(err)
	}

	return n
}

// A save that changes the content is a revision; one that only moves the
// page in the list is not. Restoring an older one writes its content back
// and is itself recorded.
func TestRevisionsRecordSavesAndRestore(t *testing.T) {
	client, panel := blogAdmin(t)
	pageEditor(panel, 11).Form("pageEditor").Fill(admintest.Bag{"heading": map[string]any{"en": "Old heading"}}).
		Submit().AssertHasNoErrors()
	pageEditor(panel, 11).Form("pageEditor").Fill(admintest.Bag{"sort_order": 9}).Submit().AssertHasNoErrors()
	if n := revisionCount(t, client, 11); n != 1 {
		t.Fatalf("revisions = %d, want 1 (a sort-only save is not one)", n)
	}
	pageEditor(panel, 11).Form("pageEditor").Fill(admintest.Bag{"heading": map[string]any{"en": "New heading"}}).
		Submit().AssertHasNoErrors()
	if got := column(t, client, "tbtop_page_revisions", "user_id", "page_id", 11, "kind", "save"); got == nil {
		t.Error("a revision names its author")
	}

	first := column(t, client, "tbtop_page_revisions", "id", "page_id", 11)
	editor := pageEditor(panel, 11).AssertActionVisible("pageRevisions")
	editor.CallAction(fmt.Sprintf("pageRevisionRestore_%v", first)).
		AssertNotified("Page restored to the selected revision").AssertRedirect("/admin/cms/pages/11/edit")
	if h := column(t, client, "tbtop_pages", "heading", "id", 11).(map[string]any); h["en"] != "Old heading" {
		t.Errorf("heading = %v", h)
	}
	if got := column(t, client, "tbtop_pages", "sort_order", "id", 11); got != int64(9) {
		t.Errorf("sort_order = %v: a restore keeps the page's place", got)
	}
	if got := column(t, client, "tbtop_page_revisions", "kind", "page_id", 11, "kind", "restore"); got != "restore" {
		t.Error("the restore is recorded")
	}
}

// A new page starts with a "create" revision.
func TestANewPageHasACreateRevision(t *testing.T) {
	client, panel := blogAdmin(t)
	panel.Page("cms/pages").OpenAction("pageCreate").Fill(admintest.Bag{
		"name": map[string]any{"en": "About"}, "slug": map[string]any{"en": "about"}, "type": "page",
	}).CallAction("pageCreateSave").AssertNotified("Page created")
	if got := column(t, client, "tbtop_page_revisions", "kind", "page_id", 15); got != "create" {
		t.Errorf("kind = %v", got)
	}
}

// The list's hidden "Updated by" column names who last saved a page.
func TestThePagesListNamesWhoUpdatedAPage(t *testing.T) {
	client, panel := blogAdmin(t)
	pageEditor(panel, 11).Form("pageEditor").Fill(admintest.Bag{"heading": map[string]any{"en": "New"}}).Submit().AssertHasNoErrors()
	name := column(t, client, "users", "name", "email", "admin@example.com")
	if name == "" || name == nil {
		name = "admin@example.com"
	}
	panel.Page("cms/pages").Table("cms_pages").Fetch().AssertCell(11, "updated_by_name", name)
}
