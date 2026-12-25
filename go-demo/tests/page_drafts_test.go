package tests

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/DiVotek/tbtop/packages/go/admin"
	"github.com/DiVotek/tbtop/packages/go/admin/admintest"
	"go.laravel.com/db"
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
	shows(t, client, "/blog/first-post?draft=1", "Preview of edits that are not published yet", true)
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

	// Restoring over a draft keeps the edits it replaces.
	saveDraft(panel, 11, heading("A day of work")).AssertHasNoErrors()
	pageEditor(panel, 11).CallAction(fmt.Sprintf("pageRevisionRestore_%v", id))
	shows(t, client, "/blog/first-post?draft=1", "Dropped heading", true)
	kept, err := db.Table("tbtop_page_revisions").WhereEq("page_id", 11).WhereEq("kind", "discard").Pluck[string](client.Context(), "payload")
	if err != nil || !strings.Contains(strings.Join(kept, ""), "A day of work") {
		t.Errorf("the replaced draft is in no revision: %v, %v", kept, err)
	}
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

// draftsAPI is the blog with Config.Drafts on, its guest and API clients.
func draftsAPI(t *testing.T) (*laraveltest.Client, *laraveltest.Client) {
	t.Helper()
	guest, _, _ := draftsAdmin(t)

	return guest, guest.WithToken(goldenToken)
}

func enHeading(text string) map[string]any {
	return map[string]any{"translations": map[string]any{"en": map[string]any{"heading": text}}}
}

func headingOf(page map[string]any) any {
	return page["translations"].(map[string]any)["en"].(map[string]any)["heading"]
}

// An API write of a published page fills its draft: reads answer with it,
// live=1 with the page, and publish puts it on the site.
func TestAnAPIWriteOfAPublishedPageWaitsInItsDraft(t *testing.T) {
	guest, as := draftsAPI(t)
	page := status(t, as.PatchJSON(api+"/pages/11", enHeading("From the API")), 200)
	if page["draft"] != true || headingOf(page) != "From the API" || page["display_state"] != "published" {
		t.Errorf("answer: draft %v, heading %v, state %v", page["draft"], headingOf(page), page["display_state"])
	}
	shows(t, guest, "/blog/first-post", "From the API", false)
	link, _ := page["preview_url"].(map[string]any)["en"].(string)
	if link == "" {
		t.Fatal("a draft has a preview_url")
	}
	shows(t, guest, strings.TrimPrefix(link, "http://localhost"), "From the API", true)

	if live := status(t, as.GetJSON(api+"/pages/11?live=1"), 200); headingOf(live) == "From the API" || live["draft"] != true {
		t.Errorf("live=1: draft %v, heading %v", live["draft"], headingOf(live))
	}
	for _, row := range status(t, as.GetJSON(api+"/pages"), 200)["data"].([]any) {
		row := row.(map[string]any)
		if is11 := asJSON(row["id"]) == "11"; row["draft"] != is11 || is11 && headingOf(row) != "From the API" {
			t.Errorf("list row %v: draft %v, heading %v", row["id"], row["draft"], headingOf(row))
		}
	}

	stale := page["lock_version"]
	page = status(t, as.PatchJSON(api+"/pages/11", map[string]any{"external_id": "ext-11", "translations": map[string]any{"en": map[string]any{"summary": "Short"}}}), 200)
	if headingOf(page) != "From the API" || page["external_id"] != "ext-11" {
		t.Errorf("a second write lost the first: %v, %v", headingOf(page), page["external_id"])
	}
	if got := status(t, as.GetJSON(api+"/pages/11?live=1"), 200)["external_id"]; got != "ext-11" {
		t.Errorf("external_id = %v: it is not content, it is written at once", got)
	}
	status(t, as.WithHeader("If-Match", `"`+asJSON(stale)+`"`).PatchJSON(api+"/pages/11", enHeading("Stale")), 412)

	page = status(t, as.PostJSON(api+"/pages/11/publish", nil), 200)
	if page["draft"] != false || headingOf(page) != "From the API" {
		t.Errorf("published: draft %v, heading %v", page["draft"], headingOf(page))
	}
	shows(t, guest, "/blog/first-post", "From the API", true)
	status(t, as.PostJSON(api+"/pages/11/publish", nil), 409)
}

// "publish": true writes the page at once with the rest of its draft; a page
// or a block that is not whole keeps the draft off the site.
func TestAnAPIWriteCanPublishAtOnce(t *testing.T) {
	guest, as := draftsAPI(t)
	status(t, as.PatchJSON(api+"/pages/11", enHeading("Waiting heading")), 200)
	body := map[string]any{"publish": true, "translations": map[string]any{"en": map[string]any{"summary": "Sent now"}}}
	if page := status(t, as.PatchJSON(api+"/pages/11", body), 200); page["draft"] != false {
		t.Errorf("draft = %v", page["draft"])
	}
	shows(t, guest, "/blog/first-post", "Waiting heading", true)
	status(t, as.PatchJSON(api+"/pages/13", body), 422)

	status(t, as.PatchJSON(api+"/pages/11", map[string]any{"translations": map[string]any{"en": map[string]any{"name": ""}}}), 422)
	status(t, as.PutJSON(api+"/pages/1/blocks", map[string]any{"blocks": []any{}}), 200)
	if n := len(column(t, guest, "tbtop_pages", "content", "id", 1).([]any)); n == 0 {
		t.Error("PUT blocks emptied the published page")
	}
	status(t, as.PutJSON(api+"/pages/1/blocks", map[string]any{"publish": true, "blocks": []any{}}), 200)
	if n := len(column(t, guest, "tbtop_pages", "content", "id", 1).([]any)); n != 0 {
		t.Errorf("publish: true left %d blocks", n)
	}
}

// The MCP operations write drafts as the API does.
func TestAnMCPWriteWaitsInTheDraft(t *testing.T) {
	guest, _ := draftsAPI(t)
	got, refused := toolCall(t, guest, goldenToken, "cms.pages.update", map[string]any{
		"id": 11, "translations": map[string]any{"en": map[string]any{"heading": "From an agent"}}})
	if refused || got["draft"] != true {
		t.Fatalf("update = %v", got)
	}
	live, _ := toolCall(t, guest, goldenToken, "cms.pages.get", map[string]any{"id": 11, "live": true})
	if headingOf(live) == "From an agent" {
		t.Error("live: true shows the draft")
	}
	list, _ := toolCall(t, guest, goldenToken, "cms.pages.list", nil)
	if !strings.Contains(asJSON(list), `"draft":true`) {
		t.Errorf("list = %v", list)
	}
	got, refused = toolCall(t, guest, goldenToken, "cms.pages.publish", map[string]any{"id": 11, "lock_version": got["lock_version"]})
	if refused || got["draft"] != false {
		t.Errorf("publish = %v", got)
	}
	shows(t, guest, "/blog/first-post", "From an agent", true)
}

// inMinutes is a time n minutes from the client's now, as the editor's
// datetime field sends it.
func inMinutes(client *laraveltest.Client, n int) string {
	return client.Now().Add(time.Duration(n) * time.Minute).UTC().Format("2006-01-02 15:04:05")
}

// A draft saved with a time goes live by itself at the next schedule run
// after it, a late one too; the page's own publish date stays.
func TestAScheduledDraftPublishesItself(t *testing.T) {
	guest, client, panel := draftsAdmin(t)
	published := column(t, client, "tbtop_pages", "published_at", "id", 11)
	at := inMinutes(client, 60)
	bag := heading("Scheduled heading")
	bag["draft_publish_at"] = at
	pageEditor(panel, 11).Form("pageEditor").Fill(bag).Submit().AssertHasErrors("draft_publish_at")
	saveDraft(panel, 11, admintest.Bag{"draft_publish_at": at}).AssertHasErrors("draft_publish_at")
	past := heading("Late")
	past["draft_publish_at"] = inMinutes(client, -5)
	saveDraft(panel, 11, past).AssertHasErrors("draft_publish_at")

	saveDraft(panel, 11, bag).AssertHasNoErrors()
	// A later edit keeps the date.
	saveDraft(panel, 11, admintest.Bag{"summary": map[string]any{"en": "Edited since"}}).AssertHasNoErrors()
	client.Command("schedule:run").AssertSuccessful()
	shows(t, guest, "/blog/first-post", "Scheduled heading", false)

	client.TravelTo(client.Now().Add(3 * time.Hour))
	client.Command("schedule:run").AssertSuccessful()
	shows(t, guest, "/blog/first-post", "Scheduled heading", true)
	if got := column(t, client, "tbtop_pages", "published_at", "id", 11); fmt.Sprint(got) != fmt.Sprint(published) {
		t.Errorf("published_at = %v, was %v", got, published)
	}
	pageEditor(panel, 11).AssertActionHidden("pageDraftDiscard")
}

// A scheduled draft that cannot go live leaves the site as it is, stays a
// draft without a date and tells the staff why.
func TestAScheduledDraftThatCannotGoLiveRingsTheStaff(t *testing.T) {
	guest, client, panel := draftsAdmin(t)
	bag := heading("Broken heading")
	bag["draft_publish_at"] = inMinutes(client, 10)
	saveDraft(panel, 11, bag).AssertHasNoErrors()
	saveDraft(panel, 11, admintest.Bag{"name": map[string]any{"en": "Post", "uk": ""}}).AssertHasNoErrors()

	client.TravelTo(client.Now().Add(time.Hour))
	client.Command("schedule:run").AssertSuccessful()
	client.Command("schedule:run").AssertSuccessful()
	shows(t, guest, "/blog/first-post", "Broken heading", false)
	shows(t, client, "/blog/first-post?draft=1", "Broken heading", true)
	pageEditor(panel, 11).AssertFieldValue("draft_publish_at", nil)
	if n, _ := db.Table("notifications").WhereEq("notifiable_id", user(t, client, "admin@example.com").ID).Count(client.Context()); n != 1 {
		t.Fatalf("%d bell entries after two runs, want one", n)
	}
	data := column(t, client, "notifications", "data").(map[string]any)
	if data["title"] != "Page edits did not go live" || !strings.Contains(asJSON(data["body"]), "uk") {
		t.Errorf("the bell entry = %v", data)
	}
}

// vacancy is a page type whose form has a required field and one with a rule.
type vacancy struct{}

func (vacancy) Key() string { return "vacancy" }
func (vacancy) Fields(s *admin.S) []admin.Node {
	return []admin.Node{s.Text("salary").Label("Salary").Required(), s.Text("apply").Label("Apply").Rules("url")}
}

// A date and the API's publish refuse what Publish in the editor would, and
// an old gap of the live page does not hold an unrelated edit back.
func TestWhatKeepsADraftOffTheSite(t *testing.T) {
	options := bootstrap.OptionsWith(func(c *cms.Config) {
		c.Drafts = true
		c.PageTypes = append(c.PageTypes, vacancy{})
	}, nil)
	good := `{"salary":"100","apply":"https://a.example"}`
	for _, tc := range []struct {
		name string
		page db.Values
		edit admintest.Bag
		want []string
	}{
		{"a required field emptied", nil, admintest.Bag{"field_salary": ""}, []string{"Salary"}},
		{"a rule broken", nil, admintest.Bag{"field_apply": "not a url"}, []string{"Apply"}},
		{"a name removed", nil, admintest.Bag{"name": map[string]any{"en": "Post", "uk": ""}}, []string{"uk"}},
		{"a good edit", nil, heading("Edited"), nil},
		{"an old empty field", db.Values{"fields": `{"apply":"https://a.example"}`}, heading("Edited"), nil},
		{"a second gap", db.Values{"fields": `{}`}, admintest.Bag{"field_apply": "not a url"}, []string{"Apply"}},
		{"an old missing name", db.Values{"name": `{"en":"First post"}`}, heading("Edited"), nil},
		{"an old unknown block", db.Values{"content": `[{"id":"old1","kind":"gone_kind","active":true,"sort":0,"data":{}}]`}, heading("Edited"), nil},
		{"off the site by then", nil, admintest.Bag{"unpublish_at": "2030-01-01 00:00:00", "draft_publish_at": "2030-01-02 00:00:00"}, []string{"unpublish date"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			guest := newTestClient(t, options, testEnv(t), laraveltest.RefreshDatabase)
			seedScenario(t, guest, "blog")
			client := guest.ActingAs(adminUser(t, guest, "admin@example.com"))
			panel := admintest.New(t, client.Client, "/admin")
			values := db.Values{"type": "vacancy", "subtype": nil, "parent_id": nil, "fields": good}
			for column, v := range tc.page {
				values[column] = v
			}
			if _, err := db.Table("tbtop_pages").WhereEq("id", 11).Update(client.Context(), values); err != nil {
				t.Fatal(err)
			}
			at, own := tc.edit["draft_publish_at"]
			delete(tc.edit, "draft_publish_at")
			saveDraft(panel, 11, tc.edit).AssertHasNoErrors()
			if !own {
				at = inMinutes(client, 10)
			}
			dated := saveDraft(panel, 11, admintest.Bag{"draft_publish_at": at})
			res := guest.WithToken(goldenToken).PostJSON(api+"/pages/11/publish", map[string]any{"publish_at": strings.Replace(at.(string), " ", "T", 1) + "Z"})
			if tc.want == nil {
				dated.AssertHasNoErrors()
				status(t, res, 200)
				client.TravelTo(client.Now().Add(time.Hour))
				client.Command("schedule:run").AssertSuccessful()
				if n, _ := db.Table("tbtop_page_drafts").Count(client.Context()); n != 0 {
					t.Error("the draft did not go live at its time")
				}

				return
			}
			dated.AssertHasErrors("draft_publish_at")
			status(t, res, 422)
			for _, want := range tc.want {
				if !strings.Contains(dated.Response().Body, want) || !strings.Contains(res.Body, want) {
					t.Errorf("no %q in the reasons: editor %s, API %s", want, truncate(dated.Response().Body), truncate(res.Body))
				}
			}
			if !own {
				status(t, guest.WithToken(goldenToken).PostJSON(api+"/pages/11/publish", nil), 422)
			}
		})
	}
}

// A change made on the page itself under a draft is not written over unseen:
// the schedule and the API's publish refuse until someone takes it as known.
func TestADraftDoesNotSilentlyReplaceANewerChange(t *testing.T) {
	setup := func(t *testing.T) (guest, client *laraveltest.Client, panel *admintest.Panel, correct func(string)) {
		options := bootstrap.OptionsWith(func(c *cms.Config) { c.Drafts = true }, nil)
		guest = newTestClient(t, options, testEnv(t), laraveltest.RefreshDatabase)
		seedScenario(t, guest, "blog")
		client = guest.ActingAs(adminUser(t, guest, "admin@example.com"))
		site := options.Packages[0].(*cms.CMS)

		return guest, client, admintest.New(t, client.Client, "/admin"), func(text string) {
			t.Helper()
			if _, err := site.Pages().Update(client.Context(), 11, enHeading(text)); err != nil {
				t.Fatal(err)
			}
		}
	}
	dated := func(client *laraveltest.Client, minutes int) admintest.Bag {
		bag := heading("Draft heading")
		bag["draft_publish_at"] = inMinutes(client, minutes)

		return bag
	}
	t.Run("the schedule", func(t *testing.T) {
		guest, client, panel, correct := setup(t)
		saveDraft(panel, 11, dated(client, 10)).AssertHasNoErrors()
		correct("Host correction")
		client.TravelTo(client.Now().Add(time.Hour))
		client.Command("schedule:run").AssertSuccessful()
		shows(t, guest, "/blog/first-post", "Host correction", true)
		if n, _ := db.Table("notifications").Count(client.Context()); n == 0 {
			t.Error("nobody was told that the edits did not go live")
		}
		// The editor has shown the change: a new date takes it as known.
		saveDraft(panel, 11, dated(client, 10)).AssertHasNoErrors()
		client.TravelTo(client.Now().Add(time.Hour))
		client.Command("schedule:run").AssertSuccessful()
		shows(t, guest, "/blog/first-post", "Draft heading", true)
	})
	t.Run("the API", func(t *testing.T) {
		guest, _, panel, correct := setup(t)
		as := guest.WithToken(goldenToken)
		saveDraft(panel, 11, heading("Draft heading")).AssertHasNoErrors()
		correct("Host correction")
		// A save of another field does not hide the change.
		status(t, as.PatchJSON(api+"/pages/11", map[string]any{"translations": map[string]any{"en": map[string]any{"summary": "x"}}}), 200)
		if !strings.Contains(pageEditor(panel, 11).Response().Body, "changed after this draft was saved") {
			t.Error("the editor does not warn after another save")
		}
		status(t, as.PostJSON(api+"/pages/11/publish", nil), 422)
		shows(t, guest, "/blog/first-post", "Host correction", true)
		if _, refused := toolCall(t, guest, goldenToken, "cms.pages.publish", map[string]any{"id": 11}); !refused {
			t.Error("the MCP publish went through")
		}
		if got, refused := toolCall(t, guest, goldenToken, "cms.pages.publish", map[string]any{"id": 11, "overwrite": true}); refused {
			t.Errorf("overwrite: true is refused: %v", got)
		}
		shows(t, guest, "/blog/first-post", "Draft heading", true)
	})
}

// A source-backed page its host takes down does not come back by a draft's date.
func TestASourcePageTakenDownStaysDown(t *testing.T) {
	options := bootstrap.OptionsWith(func(c *cms.Config) {
		c.Drafts = true
		c.PageTypes = append(c.PageTypes, item{})
		c.Blocks = append(c.Blocks, itemCard{})
	}, nil)
	guest, site := itemsClientWith(t, options)
	client := guest.ActingAs(adminUser(t, guest, "admin@example.com"))
	id := int(ensure(t, client, site, phoneA("published")).Page.ID)
	bag := heading("Sale")
	bag["draft_publish_at"] = inMinutes(client, 10)
	saveDraft(admintest.New(t, client.Client, "/admin"), id, bag).AssertHasNoErrors()
	ensure(t, client, site, phoneA("draft"))
	client.TravelTo(client.Now().Add(time.Hour))
	client.Command("schedule:run").AssertSuccessful()
	guest.Get("/phone-a").AssertNotFound()
}

// Unpublish takes the date of a scheduled draft away: the page does not come
// back by itself.
func TestUnpublishCancelsAScheduledDraft(t *testing.T) {
	guest, client, panel := draftsAdmin(t)
	bag := heading("Scheduled heading")
	bag["draft_publish_at"] = inMinutes(client, 10)
	saveDraft(panel, 11, bag).AssertHasNoErrors()
	pageEditor(panel, 11).CallAction("pageUnpublish")
	client.TravelTo(client.Now().Add(time.Hour))
	client.Command("schedule:run").AssertSuccessful()
	guest.Get("/blog/first-post").AssertNotFound()
}

// publish_at of the API's publish schedules the draft, null takes it away.
func TestTheAPISchedulesADraft(t *testing.T) {
	guest, as := draftsAPI(t)
	publish := func(at any, want int) map[string]any {
		t.Helper()

		return status(t, as.PostJSON(api+"/pages/11/publish", map[string]any{"publish_at": at}), want)
	}
	at := guest.Now().Add(time.Hour).UTC().Truncate(time.Second).Format(time.RFC3339)
	publish(at, 409)
	status(t, as.PatchJSON(api+"/pages/11", enHeading("Scheduled heading")), 200)
	publish("2001-01-01", 422)
	if page := publish(at, 200); page["draft"] != true || page["publish_at"] == nil {
		t.Errorf("scheduled: draft %v, publish_at %v", page["draft"], page["publish_at"])
	}
	if page := publish(nil, 200); page["publish_at"] != nil {
		t.Errorf("publish_at = %v after null", page["publish_at"])
	}
	publish(at, 200)
	guest.TravelTo(guest.Now().Add(2 * time.Hour))
	guest.Command("schedule:run").AssertSuccessful()
	shows(t, guest, "/blog/first-post", "Scheduled heading", true)
}

// A shared block only a draft places is in use, and Apply of a category's
// starter reaches the drafts below it, or publishing one would undo it.
func TestDraftsCountAsPlacesOfSharedAndStarterBlocks(t *testing.T) {
	guest, client, panel := draftsAdmin(t)
	as := guest.WithToken(goldenToken)
	shared := status(t, as.PostJSON(api+"/shared-blocks", map[string]any{"kind": "callback", "name": "Call me", "data": map[string]any{}}), 201)["id"]
	status(t, as.PutJSON(api+"/pages/11/blocks", map[string]any{"blocks": []any{map[string]any{"shared": shared}}}), 200)
	status(t, as.Delete(api+"/shared-blocks/"+asJSON(shared)), 409)

	pageEditor(panel, 10).CallAction("pageStarterBlockAdd_article_faq").AssertNotified("Block added to the starter")
	pageEditor(panel, 10).CallAction("pageStarterBlocksApply_article").AssertNotified("Starter blocks applied to 4 pages")
	live := column(t, client, "tbtop_pages", "content", "id", 11).([]any)
	draft := column(t, client, "tbtop_page_drafts", "payload", "page_id", 11).(map[string]any)["content"].([]any)
	if len(draft) != 2 || !strings.Contains(asJSON(draft), `"shared"`) {
		t.Fatalf("draft = %s", asJSON(draft))
	}
	for _, block := range draft {
		if b := block.(map[string]any); b["kind"] == "faq" && !strings.Contains(asJSON(live), asJSON(b["id"])) {
			t.Errorf("the starter's block has another id in the draft: %s, live %s", asJSON(b), asJSON(live))
		}
	}
	if body := pageEditor(panel, 11).Response().Body; strings.Contains(body, "changed after this draft was saved") {
		t.Error("the editor takes Apply for someone else's change")
	}
}

// Drafts left behind once Config.Drafts is off are doctor's to say; the page
// saves as on any site without them.
func TestDraftsLeftWithDraftsOff(t *testing.T) {
	client, panel := blogAdmin(t)
	client.Command("cms:doctor").AssertOutputContains("[OK] Page drafts: Off")
	if err := db.Table("tbtop_page_drafts").Insert(client.Context(), db.Values{
		"page_id": 11, "payload": `{"heading":{"en":"Left"}}`, "base": "{}", "slugs": "{}",
	}); err != nil {
		t.Fatal(err)
	}
	client.Command("cms:doctor").AssertOutputContains("[WARN] Page drafts: Config.Drafts is off, but drafts are left: 1.")
	pageEditor(panel, 11).AssertFieldVisible("status").Form("pageEditor").Fill(heading("Live at once")).Submit().AssertHasNoErrors()
	shows(t, client, "/blog/first-post", "Live at once", true)
}
