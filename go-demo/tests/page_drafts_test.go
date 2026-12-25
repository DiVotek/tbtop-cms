package tests

import (
	"fmt"
	"strings"
	"testing"

	"github.com/DiVotek/tbtop/packages/go/admin/admintest"
	"go.laravel.com/laraveltest"

	"demo/bootstrap"

	"github.com/DiVotek/tbtop-cms/go/cms"
)

// draftsAdmin is the blog with Config.Drafts on: a guest, and an admin's
// client and panel. Page 11 is a published article, 13 an unpublished one.
func draftsAdmin(t *testing.T) (*laraveltest.Client, *laraveltest.Client, *admintest.Panel) {
	t.Helper()
	options := bootstrap.OptionsWith(func(c *cms.Config) { c.Drafts = true }, nil)
	guest := newTestClient(t, options, testEnv(t), laraveltest.RefreshDatabase)
	seedScenario(t, guest, "blog")
	client := guest.ActingAs(adminUser(t, guest, "admin@example.com"))

	return guest, client, admintest.New(t, client.Client, "/admin")
}

func heading(text string) admintest.Bag {
	return admintest.Bag{"heading": map[string]any{"en": text}}
}

// saveDraft fills the editor of a page and presses "Save draft".
func saveDraft(panel *admintest.Panel, id int, bag admintest.Bag) *admintest.Result {
	return pageEditor(panel, id).Form("pageEditor").Fill(bag).CallAction("save")
}

func shows(t *testing.T, client *laraveltest.Client, path, text string, want bool) {
	t.Helper()
	res := client.WithHeader("X-Inertia", "true").Get(path).AssertOK()
	if got := strings.Contains(res.Body, text); got != want {
		t.Errorf("%s shows %q = %v, want %v", path, text, got, want)
	}
}

// Save on a published page fills a draft only an admin (or a signed link)
// sees; Publish puts it on the site, slug included, and leaves no draft.
func TestADraftWaitsForPublish(t *testing.T) {
	guest, client, panel := draftsAdmin(t)
	before := column(t, client, "tbtop_pages", "updated_at", "id", 11)

	saveDraft(panel, 11, admintest.Bag{
		"heading": map[string]any{"en": "Draft heading"}, "slug": map[string]any{"en": "renamed"}, "sort_order": 7,
	}).AssertHasNoErrors().AssertNotified("Draft saved. The site keeps the published version.")
	shows(t, guest, "/blog/first-post", "Draft heading", false)
	shows(t, guest, "/blog/first-post?draft=1", "Draft heading", false)
	shows(t, client, "/blog/first-post", "Draft heading", false)
	shows(t, client, "/blog/first-post?draft=1", "Draft heading", true)
	if got := client.Get("/blog/first-post?draft=1").Header.Get("X-Robots-Tag"); got != "noindex" {
		t.Errorf("X-Robots-Tag = %q, want noindex", got)
	}
	if got := column(t, client, "tbtop_pages", "updated_at", "id", 11); fmt.Sprint(got) != fmt.Sprint(before) {
		t.Errorf("a draft save moved updated_at: %v, was %v", got, before)
	}
	pageEditor(panel, 11).AssertActionVisible("pageDraftView").AssertActionVisible("pageDraftDiscard").
		Form("pageEditor").Fill(admintest.Bag{"summary": map[string]any{"en": "Second save"}}).CallAction("save").AssertHasNoErrors()
	panel.Page("cms/pages").Table("cms_pages").Filter("draft_state", "edited").Fetch().
		AssertCanSeeRecords(11).AssertCountRecords(1).AssertCell(11, "draft_state", "Unpublished edits")

	pageEditor(panel, 11).Form("pageEditor").Submit().AssertHasNoErrors().AssertNotified("Published.")
	shows(t, guest, "/blog/renamed", "Draft heading", true)
	if got := column(t, client, "tbtop_pages", "sort_order", "id", 11); got != int64(7) {
		t.Errorf("sort_order = %v, want the draft's 7", got)
	}
	pageEditor(panel, 11).AssertActionHidden("pageDraftDiscard").AssertActionHidden("pageDraftView")
	panel.Page("cms/pages").Table("cms_pages").Filter("draft_state", "edited").Fetch().AssertCountRecords(0)
}

// The editor's signed link shows the draft of a published page to a guest.
func TestAPublishedPagesDraftHasAPreviewLink(t *testing.T) {
	guest, _, panel := draftsAdmin(t)
	pageEditor(panel, 11).AssertActionHidden("pagePreviewLink")
	saveDraft(panel, 11, heading("Draft heading")).AssertHasNoErrors()
	body := strings.ReplaceAll(pageEditor(panel, 11).OpenAction("pagePreviewLink").Response().Body, `\u0026`, "&")
	i := strings.Index(body, "/blog/first-post?draft=1&")
	if i < 0 {
		t.Fatalf("no signed draft link: %s", truncate(body))
	}
	path := body[i : i+strings.IndexAny(body[i:], `"\`)]
	shows(t, guest, path, "Draft heading", true)
	shows(t, guest, strings.Replace(path, "signature=", "signature=0", 1), "Draft heading", false)
	shows(t, guest, strings.Replace(path, "draft=1&", "", 1), "Draft heading", false)
}

// Discard drops the draft and keeps it as a revision; restoring it, or any
// other, fills a draft again and leaves the site alone.
func TestADiscardedDraftCanBeRestored(t *testing.T) {
	guest, client, panel := draftsAdmin(t)
	saveDraft(panel, 11, heading("Dropped heading")).AssertHasNoErrors()
	pageEditor(panel, 11).CallAction("pageDraftDiscard").AssertNotified("Edits discarded")
	pageEditor(panel, 11).AssertActionHidden("pageDraftDiscard")
	shows(t, client, "/blog/first-post?draft=1", "Dropped heading", false)

	id := column(t, client, "tbtop_page_revisions", "id", "page_id", 11, "kind", "discard")
	pageEditor(panel, 11).CallAction(fmt.Sprintf("pageRevisionRestore_%v", id)).AssertNotified("Page restored to the selected revision")
	shows(t, guest, "/blog/first-post", "Dropped heading", false)
	shows(t, client, "/blog/first-post?draft=1", "Dropped heading", true)
}

// Two editors of one draft: the later save is refused, as on the page itself.
func TestAStaleDraftSaveIsRefused(t *testing.T) {
	_, client, panel := draftsAdmin(t)
	first, second := pageEditor(panel, 11), pageEditor(panel, 11)
	first.Form("pageEditor").Fill(heading("First")).CallAction("save").AssertHasNoErrors()
	for _, act := range []func() *admintest.Result{
		func() *admintest.Result { return second.Form("pageEditor").Fill(heading("Second")).CallAction("save") },
		func() *admintest.Result { return second.Form("pageEditor").Fill(heading("Second")).Submit() },
	} {
		if res := act(); strings.Contains(res.Response().Body, "Draft saved") || strings.Contains(res.Response().Body, "Published.") {
			t.Errorf("a stale save went through: %s", truncate(res.Response().Body))
		}
	}
	shows(t, client, "/blog/first-post?draft=1", "First", true)
}

// Unpublish takes the page down and keeps its draft; Publish brings it back
// with the draft. A page that was never published has no draft: it saves as
// before, by its status.
func TestUnpublishKeepsTheDraft(t *testing.T) {
	guest, client, panel := draftsAdmin(t)
	pageEditor(panel, 11).AssertFieldHidden("status")
	saveDraft(panel, 11, heading("Draft heading")).AssertHasNoErrors()
	pageEditor(panel, 11).CallAction("pageUnpublish").AssertNotified("Page unpublished")
	guest.Get("/blog/first-post").AssertNotFound()
	shows(t, client, "/blog/first-post?draft=1", "Draft heading", true)
	pageEditor(panel, 11).AssertActionHidden("pageUnpublish").Form("pageEditor").Submit().AssertHasNoErrors()
	shows(t, guest, "/blog/first-post", "Draft heading", true)

	pageEditor(panel, 13).AssertFieldVisible("status").AssertActionHidden("pageUnpublish").
		Form("pageEditor").Fill(heading("Still a draft")).Submit().AssertHasNoErrors().AssertNotified("Saved.")
	if h := column(t, client, "tbtop_pages", "heading", "id", 13).(map[string]any); h["en"] != "Still a draft" {
		t.Errorf("heading = %v", h)
	}
}

// Blocks added to a published page wait in the draft too.
func TestABlockAddedToAPublishedPageWaitsInTheDraft(t *testing.T) {
	_, client, panel := draftsAdmin(t)
	before := fmt.Sprint(column(t, client, "tbtop_pages", "content", "id", 1))
	pageEditor(panel, 1).Form("pageEditor").CallAction("addBlock_callback").AssertHasNoErrors()
	if got := fmt.Sprint(column(t, client, "tbtop_pages", "content", "id", 1)); got != before {
		t.Errorf("the page's content changed: %s", got)
	}
	draft := fmt.Sprint(column(t, client, "tbtop_page_drafts", "payload", "page_id", 1))
	if !strings.Contains(draft, "callback") {
		t.Errorf("the draft has no new block: %s", draft)
	}
}
