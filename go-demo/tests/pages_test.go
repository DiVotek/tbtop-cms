package tests

import (
	"testing"

	"github.com/DiVotek/tbtop/packages/go/admin/admintest"
	"go.laravel.com/db"
	"go.laravel.com/laraveltest"
)

func pageEditor(panel *admintest.Panel, id int) *admintest.Page {
	return panel.Page("cms/pages/{page}/edit", admintest.Params{"page": id}).AssertOK()
}

func slugPath(t *testing.T, client *laraveltest.Client, id int, locale string) any {
	t.Helper()

	return column(t, client, "tbtop_page_slugs", "path", "page_id", id, "locale", locale)
}

func TestThePagesListHasATabPerTypeAndTheTrash(t *testing.T) {
	_, panel := blogAdmin(t)
	table := panel.Page("cms/pages").AssertOK().Table("cms_pages")
	table.Fetch().AssertTabCount("all", 6).AssertTabCount("type_category", 1).
		AssertTabCount("type_article", 4).AssertTabCount("deleted", 0)
	table.Tab("type_article").Fetch().AssertCanSeeRecords(11, 12, 13, 14).AssertCanNotSeeRecords(1, 10)
	panel.Page("cms/pages").Table("cms_pages").Filter("display_state", "draft").Fetch().AssertCanSeeRecords(13).AssertCountRecords(1)
	panel.Page("cms/pages").Table("cms_pages").Filter("parent_id", "10").Fetch().AssertCountRecords(4)
}

func TestANewPageIsCreatedUnderItsCategory(t *testing.T) {
	client, panel := blogAdmin(t)
	create := func(bag admintest.Bag) *admintest.Result {
		return panel.Page("cms/pages").OpenAction("pageCreate").Fill(bag).CallAction("pageCreateSave")
	}
	create(admintest.Bag{"name": map[string]any{"en": "Loose"}, "slug": map[string]any{"en": "loose"}, "type": "article"}).
		AssertHalted("Page type [article] requires a parent.")

	create(admintest.Bag{
		"name": map[string]any{"en": "New post"}, "slug": map[string]any{"en": "new-post"}, "type": "article", "parent_id": "10",
	}).AssertNotified("Page created").AssertRedirect("/admin/cms/pages/15/edit")
	if got := slugPath(t, client, 15, "en"); got != "blog/new-post" {
		t.Errorf("path = %v", got)
	}
	if got := column(t, client, "tbtop_pages", "status", "id", 15); got != "draft" {
		t.Errorf("status = %v", got)
	}
}

func TestDuplicateMakesADraftCopy(t *testing.T) {
	client, panel := blogAdmin(t)
	panel.Page("cms/pages").Table("cms_pages").CallRowAction("pageDuplicate", 11).AssertNotified("Page duplicated")
	if name := column(t, client, "tbtop_pages", "name", "id", 15).(map[string]any); name["en"] != "First post (copy)" {
		t.Errorf("name = %v", name)
	}
	if got := column(t, client, "tbtop_pages", "status", "id", 15); got != "draft" {
		t.Errorf("status = %v", got)
	}
	if got := slugPath(t, client, 15, "en"); got != "blog/first-post-copy" {
		t.Errorf("path = %v", got)
	}
}

func TestATrashedPageLosesItsPathAndComesBack(t *testing.T) {
	client, panel := blogAdmin(t)
	pageEditor(panel, 13).CallAction("pageEditDelete").AssertNotified("Page deleted").AssertRedirect("/admin/cms/pages")
	if n, _ := db.Table("tbtop_page_slugs").WhereEq("page_id", 13).Count(client.Context()); n != 0 {
		t.Errorf("a trashed page keeps %d slugs", n)
	}
	panel.Page("cms/pages").Table("cms_pages").Tab("deleted").Fetch().AssertCanSeeRecords(13).AssertCountRecords(1)

	panel.Page("cms/pages").Table("cms_pages").Tab("deleted").CallRowAction("pageRestore", 13).AssertNotified("Page restored")
	if got := slugPath(t, client, 13, "en"); got != "blog/draft-post" {
		t.Errorf("restored path = %v", got)
	}

	pageEditor(panel, 13).CallAction("pageEditDelete")
	panel.Page("cms/pages").Table("cms_pages").Tab("deleted").CallRowAction("pageForceDelete", 13).
		AssertNotified("Page deleted permanently")
	if n, _ := db.Table("tbtop_pages").WhereEq("id", 13).Count(client.Context()); n != 0 {
		t.Error("the page must be gone")
	}
}

func TestAPageUnderATrashedParentStaysInTheTrash(t *testing.T) {
	client, panel := blogAdmin(t)
	for _, id := range []int{11, 12, 13, 14} {
		pageEditor(panel, id).CallAction("pageEditDelete").AssertNotified("Page deleted")
	}
	pageEditor(panel, 10).CallAction("pageEditDelete").AssertNotified("Page deleted")
	panel.Page("cms/pages").Table("cms_pages").Tab("deleted").CallRowAction("pageRestore", 11).
		AssertNotified("Restore the parent page first.", "error")
	if v := column(t, client, "tbtop_pages", "deleted_at", "id", 11); v == nil {
		t.Error("the child must stay in the trash")
	}
}

func TestASlugChangeMovesTheChildrenAndLeavesARedirect(t *testing.T) {
	client, panel := blogAdmin(t)
	pageEditor(panel, 10).Form("pageEditor").Fill(admintest.Bag{
		"slug": map[string]any{"en": "news", "uk": "blog"},
	}).Submit().AssertHasNoErrors().AssertRedirect()

	if got := slugPath(t, client, 11, "en"); got != "news/first-post" {
		t.Errorf("child path = %v", got)
	}
	if got := column(t, client, "tbtop_redirects", "to_path", "from_path", "blog/first-post", "locale", "en"); got != "news/first-post" {
		t.Errorf("redirect = %v", got)
	}
	client.WithoutRedirects().Get("/blog/first-post").AssertStatus(301).AssertHeader("Location", "http://localhost/news/first-post")
}

func TestAStaleEditorFormIsRefused(t *testing.T) {
	client, panel := blogAdmin(t)
	editor := pageEditor(panel, 11)
	pageEditor(panel, 11).Form("pageEditor").Fill(admintest.Bag{"heading": map[string]any{"en": "First"}}).Submit().AssertHasNoErrors()
	editor.Form("pageEditor").Fill(admintest.Bag{"heading": map[string]any{"en": "Second"}}).Submit().
		AssertNotified("This page was changed by someone else while you were editing, so your unsaved edits were not saved. Reload the page to see the latest version.", "error")
	if h := column(t, client, "tbtop_pages", "heading", "id", 11).(map[string]any); h["en"] != "First" {
		t.Errorf("heading = %v", h)
	}
}

func TestTheEditorChecksTheTreeAndTheSchedule(t *testing.T) {
	client, panel := blogAdmin(t)
	pageEditor(panel, 11).Form("pageEditor").Fill(admintest.Bag{"parent_id": nil}).Submit().
		AssertNotified("Page type [article] requires a parent.", "error")
	pageEditor(panel, 11).Form("pageEditor").Fill(admintest.Bag{
		"status": "published", "published_at": "2026-05-02 10:00:00", "unpublish_at": "2026-05-01 10:00:00",
	}).Submit().AssertNotified("Unpublish date must be after the publish date.", "error")
	pageEditor(panel, 11).Form("pageEditor").Fill(admintest.Bag{
		"sort_order": 7, "is_indexable": false, "body": map[string]any{"en": "<p>Body</p>"},
	}).Submit().AssertHasNoErrors()
	if v := column(t, client, "tbtop_pages", "sort_order", "id", 11); v != int64(7) {
		t.Errorf("sort_order = %v", v)
	}
	if v := column(t, client, "tbtop_pages", "is_indexable", "id", 11); v != int64(0) && v != false {
		t.Errorf("is_indexable = %v", v)
	}
}
