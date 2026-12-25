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
		AssertHasErrors("parent_id") // the picker's required_if, under the field as in PHP
	// A tree rule the handler checks lands under the field too (PHP ValidationException).
	create(admintest.Bag{"name": map[string]any{"en": "Nested"}, "slug": map[string]any{"en": "nested"}, "type": "category", "parent_id": "11"}).
		AssertHasErrors("type")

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

// A trashed page keeps its path: it 404s, no other page takes it, a
// redirect may; a restore brings the same URL back, and that redirect goes once
// the page is live.
// Only a force delete frees the path.
func TestATrashedPageKeepsItsPathAndComesBack(t *testing.T) {
	client, panel := blogAdmin(t)
	pageEditor(panel, 13).CallAction("pageEditDelete").AssertNotified("Page deleted").AssertRedirect("/admin/cms/pages")
	if got := slugPath(t, client, 13, "en"); got != "blog/draft-post" {
		t.Errorf("a trashed page keeps its path, got %v", got)
	}
	panel.Page("cms/pages").Table("cms_pages").Tab("deleted").Fetch().AssertCanSeeRecords(13).AssertCountRecords(1)

	create := func(name, slug string) {
		panel.Page("cms/pages").OpenAction("pageCreate").Fill(admintest.Bag{
			"name": map[string]any{"en": name}, "slug": map[string]any{"en": slug}, "type": "article", "parent_id": "10",
		}).CallAction("pageCreateSave").AssertNotified("Page created")
	}
	create("Draft post", "draft-post")
	if got := slugPath(t, client, 15, "en"); got != "blog/draft-post-2" {
		t.Errorf("a new page takes no trashed path, got %v", got)
	}

	redirect := func(from string) *admintest.Result {
		return panel.Page("cms/redirects").OpenAction("redirectCreate").
			Fill(admintest.Bag{"from_path": from, "to_path": "/blog", "locale": "en", "status_code": "301"}).
			CallAction("redirectCreateSave")
	}
	redirect("blog/draft-post").AssertNotified("Redirect created")
	client.Get("/blog/draft-post").AssertStatus(301)

	panel.Page("cms/pages").Table("cms_pages").Tab("deleted").CallRowAction("pageRestore", 13).AssertNotified("Page restored")
	if got := slugPath(t, client, 13, "en"); got != "blog/draft-post" {
		t.Errorf("restored path = %v", got)
	}
	guest := client.NewBrowser().WithoutRedirects()
	guest.Get("/blog/draft-post").AssertStatus(301)
	pageEditor(panel, 13).Fill(admintest.Bag{"status": "published"}).Submit().AssertHasNoErrors()
	if n, _ := db.Table("tbtop_redirects").WhereEq("from_path", "blog/draft-post").Count(client.Context()); n != 0 {
		t.Errorf("the live page's path keeps %d redirects", n)
	}

	pageEditor(panel, 13).CallAction("pageEditDelete")
	panel.Page("cms/pages").Table("cms_pages").Tab("deleted").OpenRowAction("pageForceDelete", 13).CallAction("pageForceDeleteConfirm").
		AssertNotified("Page deleted permanently")
	if n, _ := db.Table("tbtop_pages").WhereEq("id", 13).Count(client.Context()); n != 0 {
		t.Error("the page must be gone")
	}
	if n, _ := db.Table("tbtop_page_slugs").WhereEq("page_id", 13).Count(client.Context()); n != 0 {
		t.Errorf("a deleted page keeps %d slugs", n)
	}
	create("Draft post", "draft-post")
	if got := slugPath(t, client, 16, "en"); got != "blog/draft-post" {
		t.Errorf("a force delete frees the path, got %v", got)
	}
}

// Visitors keep the redirect at a draft's path until the page is live, and a
// page they could never open leaves none behind when its slug changes.
func TestADraftLeavesTheRedirectsAlone(t *testing.T) {
	client, panel := blogAdmin(t)
	guest := client.NewBrowser().WithoutRedirects()
	edit := func(id int, form admintest.Bag) { // a save with nothing refused
		t.Helper()
		pageEditor(panel, id).Fill(form).Submit().AssertHasNoErrors()
	}
	slug := func(en string) admintest.Bag { return admintest.Bag{"slug": map[string]any{"en": en}} }
	leads := func(path, to string) {
		t.Helper()
		if res := guest.Get(path); res.Status != 301 || res.Header.Get("Location") != "http://localhost"+to {
			t.Errorf("%s: %d %q, want a 301 to %s", path, res.Status, res.Header.Get("Location"), to)
		}
	}

	panel.Page("cms/pages").OpenAction("pageCreate").Fill(admintest.Bag{
		"name": map[string]any{"en": "Old blog"}, "slug": map[string]any{"en": "old-blog"}, "type": "page",
	}).CallAction("pageCreateSave").AssertNotified("Page created")
	leads("/old-blog", "/blog")
	edit(15, slug("older-blog"))
	leads("/old-blog", "/blog")
	guest.Get("/older-blog").AssertStatus(404)

	// Its first publish, with a new slug in the same save.
	edit(15, admintest.Bag{"slug": map[string]any{"en": "old-blog"}, "status": "published"})
	guest.Get("/old-blog").AssertOK()
	guest.Get("/older-blog").AssertStatus(404)
	edit(15, slug("archive"))
	leads("/old-blog", "/archive")

	// Taken off the site, it still leads visitors on, and back is no loop.
	edit(15, admintest.Bag{"status": "draft"})
	edit(15, slug("old-blog"))
	leads("/archive", "/old-blog")
	guest.Get("/old-blog").AssertStatus(404)
	edit(15, admintest.Bag{"status": "published"})
	leads("/archive", "/old-blog")
	guest.Get("/old-blog").AssertOK()
}

// A child trashed under a parent that moves comes back under the parent's
// current path.
func TestARestoredPageFollowsItsParentsNewPath(t *testing.T) {
	client, panel := blogAdmin(t)
	pageEditor(panel, 13).CallAction("pageEditDelete").AssertNotified("Page deleted")
	pageEditor(panel, 10).Form("pageEditor").Fill(admintest.Bag{"slug": map[string]any{"en": "news"}}).Submit().AssertHasNoErrors()
	panel.Page("cms/pages").Table("cms_pages").Tab("deleted").CallRowAction("pageRestore", 13).AssertNotified("Page restored")
	if got := slugPath(t, client, 13, "en"); got != "news/draft-post" {
		t.Errorf("restored path = %v", got)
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
		AssertNotified("This page was changed by someone else while you were editing, so your unsaved edits were not applied — the form now shows the latest version. You can restore any earlier version from Revisions.", "error").
		AssertRedirect("/admin/cms/pages/11/edit")
	if h := column(t, client, "tbtop_pages", "heading", "id", 11).(map[string]any); h["en"] != "First" {
		t.Errorf("heading = %v", h)
	}
}

func TestTheEditorChecksTheTreeAndTheSchedule(t *testing.T) {
	client, panel := blogAdmin(t)
	pageEditor(panel, 11).Form("pageEditor").Fill(admintest.Bag{
		"status": "published", "published_at": "2026-05-02 10:00:00", "unpublish_at": "2026-05-01 10:00:00",
	}).Submit().AssertError("unpublish_at", "Unpublish date must be after the publish date.")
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

// PHP checks the tree only when type or parent change: a page whose stored
// place broke the rules (a parentless article from before the rule) still
// saves its text.
func TestAnUnmovedPageSavesWhateverItsPlace(t *testing.T) {
	client, panel := blogAdmin(t)
	if _, err := db.Table("tbtop_pages").WhereEq("id", 11).Update(client.Context(), db.Values{"parent_id": nil}); err != nil {
		t.Fatal(err)
	}
	pageEditor(panel, 11).Form("pageEditor").Fill(admintest.Bag{"heading": map[string]any{"en": "Kept"}}).Submit().
		AssertHasNoErrors().AssertRedirect()
	if h := column(t, client, "tbtop_pages", "heading", "id", 11).(map[string]any); h["en"] != "Kept" {
		t.Errorf("heading = %v", h)
	}
}

// A new page goes last among its live siblings: a trashed one holds no place
// (PHP's Page::query() leaves the trash out).
func TestANewPageSortsAfterItsLiveSiblingsOnly(t *testing.T) {
	client, panel := blogAdmin(t)
	if _, err := db.Table("tbtop_pages").WhereEq("id", 14).Update(client.Context(), db.Values{"sort_order": 99}); err != nil {
		t.Fatal(err)
	}
	pageEditor(panel, 14).CallAction("pageEditDelete").AssertNotified("Page deleted")
	orders, err := db.Table("tbtop_pages").WhereEq("parent_id", 10).WhereNull("deleted_at").Pluck[int64](client.Context(), "sort_order")
	if err != nil {
		t.Fatal(err)
	}
	want := int64(0)
	for _, o := range orders {
		want = max(want, o+1)
	}
	panel.Page("cms/pages").OpenAction("pageCreate").Fill(admintest.Bag{
		"name": map[string]any{"en": "Next"}, "slug": map[string]any{"en": "next"}, "type": "article", "parent_id": "10",
	}).CallAction("pageCreateSave").AssertNotified("Page created")
	if got := column(t, client, "tbtop_pages", "sort_order", "id", 15); got != want {
		t.Errorf("sort_order = %v, want %d", got, want)
	}
}

// A copy is a new page, so PHP's creating() checks its place: a page whose
// type lost its registration is not copied.
func TestAPageOfAnUnregisteredTypeIsNotDuplicated(t *testing.T) {
	client, panel := blogAdmin(t)
	if _, err := db.Table("tbtop_pages").WhereEq("id", 13).Update(client.Context(), db.Values{"type": "legacy"}); err != nil {
		t.Fatal(err)
	}
	before, _ := db.Table("tbtop_pages").Count(client.Context())
	panel.Page("cms/pages").Table("cms_pages").CallRowAction("pageDuplicate", 13).
		AssertNotified("Page type [legacy] is not registered.", "error")
	if n, _ := db.Table("tbtop_pages").Count(client.Context()); n != before {
		t.Errorf("pages = %d, want %d", n, before)
	}
}

// The list reads as the tree: a child right after its parent, siblings in
// the order the site lists them (sort_order, then id).
func TestThePagesListSortsByTheTree(t *testing.T) {
	client, panel := blogAdmin(t)
	create := func(bag admintest.Bag) {
		panel.Page("cms/pages").OpenAction("pageCreate").Fill(bag).CallAction("pageCreateSave").AssertNotified("Page created")
	}
	create(admintest.Bag{"name": map[string]any{"en": "News"}, "slug": map[string]any{"en": "news"}, "type": "category"})
	create(admintest.Bag{
		"name": map[string]any{"en": "Late post"}, "slug": map[string]any{"en": "late-post"}, "type": "article", "parent_id": "10",
	})
	panel.Page("cms/pages").Table("cms_pages").Fetch().AssertCanSeeRecordsInOrder(1, 10, 11, 12, 13, 14, 16, 15)

	// The first post moved last: the list follows, as the blog's archive does.
	exec(t, client, func() error {
		_, err := db.Table("tbtop_pages").WhereEq("id", 11).Update(client.Context(), db.Values{"sort_order": 5})

		return err
	})
	panel.Page("cms/pages").Table("cms_pages").Fetch().AssertCanSeeRecordsInOrder(1, 10, 12, 13, 14, 16, 11, 15)
}

// A leaf's type follows its place (PHP PageLeafType): an article whose
// category is taken away becomes a page, a page given a category an article.
func TestALeafFollowsItsPlaceInTheTree(t *testing.T) {
	client, panel := blogAdmin(t)
	editor := pageEditor(panel, 11)
	editor.AssertActionVisible("save").AssertActionVisible("saveLeafFlip")
	editor.Form("pageEditor").Fill(admintest.Bag{"parent_id": nil}).Submit().AssertHasNoErrors()
	if got := column(t, client, "tbtop_pages", "type", "id", 11); got != "page" {
		t.Errorf("type = %v, want page", got)
	}
	if got := slugPath(t, client, 11, "en"); got != "first-post" {
		t.Errorf("path = %v", got)
	}

	pageEditor(panel, 11).Form("pageEditor").Fill(admintest.Bag{"parent_id": "10"}).Submit().AssertHasNoErrors()
	if got := column(t, client, "tbtop_pages", "type", "id", 11); got != "article" {
		t.Errorf("type = %v, want article", got)
	}
	pageEditor(panel, 11).Form("pageEditor").Fill(admintest.Bag{"type": "page"}).Submit().AssertHasNoErrors()
	if got := column(t, client, "tbtop_pages", "parent_id", "id", 11); got != nil {
		t.Errorf("parent_id = %v, want none", got)
	}
}
