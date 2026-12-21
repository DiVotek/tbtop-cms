package tests

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/DiVotek/tbtop-cms/go/cms"
	"github.com/DiVotek/tbtop/packages/go/admin"
	"github.com/DiVotek/tbtop/packages/go/admin/admintest"
	"go.laravel.com/db"
	"go.laravel.com/laraveltest"
	"go.laravel.com/model"

	"demo/models"
)

const hero = "01JGOLDEN00000000000HERO01"

// landingAdmin is the landing scenario's database behind the admin panel.
func landingAdmin(t *testing.T) (*laraveltest.Client, *admintest.Panel) {
	t.Helper()
	client := newClient(t)
	seedScenario(t, client, "landing")
	client = client.ActingAs(adminUser(t, client, "admin@example.com"))

	return client, admintest.New(t, client.Client, "/admin")
}

// adminUser creates a user with cms admin access through cms:admin:create.
func adminUser(t testing.TB, client *laraveltest.Client, email string) *models.User {
	t.Helper()
	client.Command("cms:admin:create " + email + " --password=secret-password").AssertSuccessful()

	return user(t, client, email)
}

func user(t testing.TB, client *laraveltest.Client, email string) *models.User {
	t.Helper()
	u, err := model.Query[models.User]().WhereEq("email", email).First(client.Context())
	if err != nil {
		t.Fatal(err)
	}

	return &u
}

// column is one stored column of one row, JSON-decoded when it holds JSON.
func column(t *testing.T, client *laraveltest.Client, table, col string, where ...any) any {
	t.Helper()
	q := db.Table(table)
	for i := 0; i+1 < len(where); i += 2 {
		q = q.WhereEq(where[i].(string), where[i+1])
	}
	raw, err := q.Value[any](client.Context(), col)
	if err != nil {
		t.Fatalf("%s.%s: %v", table, col, err)
	}
	if b, ok := raw.([]byte); ok {
		raw = string(b)
	}
	if s, ok := raw.(string); ok {
		var v any
		if json.Unmarshal([]byte(s), &v) == nil {
			return v
		}
	}

	return raw
}

func TestEveryCmsAdminPageRenders(t *testing.T) {
	client, panel := landingAdmin(t)
	if err := db.Table("tbtop_shared_blocks").Insert(client.Context(), db.Values{
		"name": "Banner", "kind": "Hero", "data": `{"title":{"en":"Hi"}}`, "lock_version": 0,
	}); err != nil {
		t.Fatal(err)
	}
	insertSubmission(t, client, 1, `{"name":"Ada"}`, `["name"]`)
	insertEntry(t, client, "reviews", "published", 1, map[string]any{"author": "Ada"})
	panel.CheckPages(admin.From(client.Context()).Panel("admin"), map[string]admintest.Params{
		"cms/pages/{page}/edit":                     {"page": 1},
		"cms/layouts/{layout}":                      {"layout": "promo"},
		"cms/layouts/{layout}/areas/{area}":         {"layout": "promo", "area": "banner"},
		"cms/shared-blocks/{shared}/edit":           {"shared": 1},
		"cms/submissions/{submission}":              {"submission": 1},
		"cms/collections/{collection}/{entry}/edit": {"collection": "reviews", "entry": 1},
		"cms/audit-log/{activity}":                  {"activity": 1}, // the seed's grant
	})
}

func TestThePageEditorSavesTheFormAndTheBlocks(t *testing.T) {
	client, panel := landingAdmin(t)
	page := panel.Page("cms/pages/{page}/edit", admintest.Params{"page": 1}).AssertOK().
		AssertFieldValue("block_"+hero+"_ctaHref", "https://example.com/contact")
	page.Form("pageEditor").Fill(admintest.Bag{
		"name":                      map[string]any{"en": "About", "uk": "Про нас"},
		"block_" + hero + "_title":  map[string]any{"en": "New title", "uk": "Новий"},
		"block_" + hero + "_active": false,
	}).Submit().AssertHasNoErrors().AssertRedirect()

	if got := column(t, client, "tbtop_pages", "name", "id", 1); got.(map[string]any)["en"] != "About" {
		t.Errorf("name = %v", got)
	}
	content := column(t, client, "tbtop_pages", "content", "id", 1).([]any)
	first := content[0].(map[string]any)
	if first["active"] != false || first["data"].(map[string]any)["title"].(map[string]any)["en"] != "New title" {
		t.Errorf("hero = %v", first)
	}
	if len(content) != 4 || content[3].(map[string]any)["kind"] != "Gallery" {
		t.Errorf("a block of an unregistered kind must be kept: %v", content)
	}
}

func TestAnUnsafeLinkIsRefused(t *testing.T) {
	_, panel := landingAdmin(t)
	panel.Page("cms/pages/{page}/edit", admintest.Params{"page": 1}).Form("pageEditor").
		Fill(admintest.Bag{"block_" + hero + "_ctaHref": "javascript:alert(1)"}).
		Submit().AssertHasErrors("block_" + hero + "_ctaHref")
}

func TestBlocksAreAddedSharedDetachedAndRemoved(t *testing.T) {
	client, panel := landingAdmin(t)
	edit := func() *admintest.Page { return panel.Page("cms/pages/{page}/edit", admintest.Params{"page": 1}) }
	edit().CallAction("addBlock_faq").AssertNotified("Block added.").AssertRedirect()
	content := column(t, client, "tbtop_pages", "content", "id", 1).([]any)
	if len(content) != 5 || content[4].(map[string]any)["kind"] != "faq" {
		t.Fatalf("content = %v", content)
	}

	edit().CallAction("shareBlock_" + hero).AssertNotified("Shared: edit it on its own page from now on.")
	name := column(t, client, "tbtop_shared_blocks", "name", "id", 1)
	if name != "Hero (About us)" {
		t.Errorf("shared block name = %v", name)
	}
	row := column(t, client, "tbtop_pages", "content", "id", 1).([]any)[0].(map[string]any)
	if row["shared"] != float64(1) || row["data"] != nil {
		t.Errorf("the row must reference the shared block: %v", row)
	}
	panel.Page("cms/shared-blocks").AssertOK().AssertActionHidden("sharedBlockDelete_1")

	edit().CallAction("detachShared_" + hero).AssertNotified("Detached: this copy is edited here now.")
	row = column(t, client, "tbtop_pages", "content", "id", 1).([]any)[0].(map[string]any)
	if row["shared"] != nil || row["data"].(map[string]any)["ctaHref"] != "https://example.com/contact" {
		t.Errorf("detach must copy the data back: %v", row)
	}

	edit().CallAction("removeBlock_" + hero).AssertNotified("Block removed.")
	if content := column(t, client, "tbtop_pages", "content", "id", 1).([]any); len(content) != 4 {
		t.Errorf("content = %v", content)
	}
}

func TestASharedBlockIsCreatedEditedWithALockAndDeleted(t *testing.T) {
	client, panel := landingAdmin(t)
	panel.Page("cms/shared-blocks").OpenAction("sharedBlockCreate").
		Fill(admintest.Bag{"name": "Banner", "kind": "Hero"}).CallAction("sharedBlockCreateSave").
		AssertModalClosed().AssertRedirect("/admin/cms/shared-blocks/1/edit")

	editor := panel.Page("cms/shared-blocks/{shared}/edit", admintest.Params{"shared": 1}).AssertOK()
	editor.Form("sharedBlockEditor").Fill(admintest.Bag{"name": "Big banner", "data_title": map[string]any{"en": "Hi"}}).
		Submit().AssertHasNoErrors().AssertNotified("Saved.")
	if v := column(t, client, "tbtop_shared_blocks", "lock_version", "id", 1); v != int64(1) {
		t.Errorf("lock_version = %v", v)
	}
	// The form still holds lock_version 0: someone else saved in between.
	editor.Form("sharedBlockEditor").Fill(admintest.Bag{"name": "Stale", "data_title": map[string]any{"en": "Old"}}).Submit().
		AssertNotified("Someone else saved this block. Reload to see their changes.", "error")

	panel.Page("cms/shared-blocks").CallAction("sharedBlockDelete_1").AssertNotified("Deleted.")
	n, _ := db.Table("tbtop_shared_blocks").Count(client.Context())
	if n != 0 {
		t.Errorf("%d shared blocks left", n)
	}
}

func TestRedirectsAreCheckedBeforeTheySave(t *testing.T) {
	client, panel := landingAdmin(t)
	create := func(from, to string) *admintest.Result {
		return panel.Page("cms/redirects").OpenAction("redirectCreate").
			Fill(admintest.Bag{"from_path": from, "to_path": to, "locale": "all", "status_code": "301"}).
			CallAction("redirectCreateSave")
	}
	create("/old", "/new").AssertNotified("Redirect created").AssertTableRefreshed("cms_redirects")
	create("new", "old").AssertHalted("This redirect would create a loop.")
	create("x", "https://evil.example/").AssertHalted("External redirect host is not allowlisted. Add it to tbtop-cms.redirects.allowed_external_hosts to allow it.")
	create("about-us", "/elsewhere").AssertHalted("A page already exists at this path.")

	table := panel.Page("cms/redirects").Table("cms_redirects").Fetch().AssertCountRecords(1)
	table.AssertCell(1, "locale", "All locales").AssertCell(1, "status_code", "301 Permanent")
	table.OpenRowAction("redirectEdit", 1).AssertFormData(admintest.Bag{
		"from_path": "old", "to_path": "new", "locale": "all", "status_code": "301",
	})
	table.OpenRowAction("redirectDelete", 1).CallAction("redirectDeleteConfirm").AssertNotified("Redirect deleted")
	if n, _ := db.Table("tbtop_redirects").Count(client.Context()); n != 0 {
		t.Errorf("%d redirects left", n)
	}
}

func TestALayoutSavesItsFieldsAndItsAreas(t *testing.T) {
	client, panel := landingAdmin(t)
	panel.Page("cms/layouts").Table("layouts").Fetch().AssertCountRecords(2)
	panel.Page("cms/layouts/{layout}", admintest.Params{"layout": "promo"}).Form("layoutFields").
		Fill(admintest.Bag{"tagline": map[string]any{"en": "Fast", "uk": "Швидко"}}).Submit().AssertNotified("Saved.")
	data := column(t, client, "tbtop_layouts", "data", "slot", "promo").(map[string]any)
	if data["tagline"].(map[string]any)["en"] != "Fast" {
		t.Errorf("promo data = %v", data)
	}

	panel.Page("cms/layouts/{layout}/areas/{area}", admintest.Params{"layout": "promo", "area": "banner"}).
		CallAction("addBlock_faq").AssertNotified("Block added.")
	content := column(t, client, "tbtop_layouts", "content", "slot", "promo.banner").([]any)
	if len(content) != 2 || content[1].(map[string]any)["kind"] != "faq" {
		t.Errorf("banner = %v", content)
	}
	panel.Page("cms/layouts/{layout}", admintest.Params{"layout": "nope"}).AssertStatus(404)
}

func TestSettingsPagesWriteTheirKeys(t *testing.T) {
	client, panel := landingAdmin(t)
	// A name stored as a string shows as the default locale's.
	panel.Page("cms/site-settings").AssertFieldValue("site_name", map[string]any{"en": "Acme", "uk": nil}).Form("siteSettings").
		Fill(admintest.Bag{"site_name": map[string]any{"en": "Acme Inc", "uk": "Акме"}}).Submit().AssertNotified("Settings saved.")
	if v, _ := column(t, client, "tbtop_settings", "value", "key", "site.name").(map[string]any); v["en"] != "Acme Inc" || v["uk"] != "Акме" {
		t.Errorf("site.name = %v", v)
	}

	panel.Page("cms/seo-settings").AssertFieldValue("seo_twitter_card", "auto").Form("seoSettings").
		Fill(admintest.Bag{"seo_type_landing_title": map[string]any{"en": "{title} | Landing"}}).Submit().AssertHasNoErrors()
	if v := column(t, client, "tbtop_settings", "value", "key", "seo.type_templates.landing.title"); v.(map[string]any)["en"] != "{title} | Landing" {
		t.Errorf("type template = %v", v)
	}

	shop := panel.Page("cms/settings/shop").AssertFieldValue("currency", "EUR")
	shop.Form("settingsGroup").Fill(admintest.Bag{"currency": "UAH"}).Submit().AssertNotified("Settings saved.")
	if v := column(t, client, "tbtop_settings", "value", "key", "shop.currency"); v != "UAH" {
		t.Errorf("shop.currency = %v", v)
	}
}

func TestTheCmsPagesSitInTheirNavGroups(t *testing.T) {
	_, panel := landingAdmin(t)
	body := panel.Page("cms/pages").AssertOK().Response().Body
	for _, want := range []string{`"Content"`, `"SEO"`, `"Settings"`, `"System"`, `/admin/cms/shared-blocks`} {
		if !strings.Contains(body, want) {
			t.Errorf("the shell lacks %s", want)
		}
	}
}

func insertSubmission(t *testing.T, client *laraveltest.Client, pageID any, payload, order string) {
	t.Helper()
	if err := db.Table("tbtop_form_submissions").Insert(client.Context(), db.Values{
		"page_id": pageID, "block_id": "01JGOLDEN00000000000FORM01", "kind": "ContactForm", "locale": "en",
		"payload": payload, "payload_order": order, "status": "handled", "lead_status": "new",
		"created_at": "2026-01-15 10:00:00", "updated_at": "2026-01-15 10:00:00",
	}); err != nil {
		t.Fatal(err)
	}
}

func TestTheInboxListsSubmissionsAndMovesTheirLeads(t *testing.T) {
	client, panel := landingAdmin(t)
	insertSubmission(t, client, 1, `{"email":"ada@example.test","name":"Ada"}`, `["name","email"]`)
	insertSubmission(t, client, 99, `{"phone":"555"}`, `["phone"]`)
	insertSubmission(t, client, nil, `{}`, `[]`)

	table := panel.Page("cms/submissions").AssertOK().Table("cms_submissions").Fetch().AssertCountRecords(3)
	table.AssertCell(1, "payload", "Ada · ada@example.test").AssertCell(1, "page", "About us").AssertCell(1, "kind", "Contact form")
	table.AssertCell(2, "payload", "555").AssertCell(2, "page", "Deleted page")
	table.AssertCell(3, "payload", "Unknown lead")
	panel.Page("cms/submissions").Table("cms_submissions").Tab("new").Fetch().AssertCountRecords(3)

	table.CallBulkAction("markProcessedSelected", []any{1, 2}).AssertNotified("Status updated to processed")
	if got := column(t, client, "tbtop_form_submissions", "lead_status", "id", 2); got != "processed" {
		t.Errorf("lead_status = %v", got)
	}
	table.CallBulkAction("deleteSelected", []any{2, 3}).AssertNotified("Deleted 2 submissions")
	if n, _ := db.Table("tbtop_form_submissions").Count(client.Context()); n != 1 {
		t.Errorf("%d submissions left", n)
	}
}

func TestOpeningASubmissionMarksItRead(t *testing.T) {
	client, panel := landingAdmin(t)
	insertSubmission(t, client, 1, `{"email":"ada@example.test","name":"Ada"}`, `["name","email"]`)
	page := panel.Page("cms/submissions/{submission}", admintest.Params{"submission": 1}).AssertOK()
	if got := column(t, client, "tbtop_form_submissions", "lead_status", "id", 1); got != "read" {
		t.Errorf("lead_status = %v, want read", got)
	}
	body := page.Response().Body
	for _, want := range []string{`"Name"`, `"Ada"`, `"Email"`} {
		if !strings.Contains(body, want) {
			t.Errorf("the submission page lacks %s", want)
		}
	}
	page.CallAction("lead_discarded").AssertNotified("Status updated to discarded").AssertRedirect("/admin/cms/submissions/1")
	if got := column(t, client, "tbtop_form_submissions", "lead_status", "id", 1); got != "discarded" {
		t.Errorf("lead_status = %v, want discarded", got)
	}
	page.CallAction("deleteSubmission").AssertRedirect("/admin/cms/submissions")
	panel.Page("cms/submissions/{submission}", admintest.Params{"submission": 1}).AssertStatus(404)
}

func TestThePageEditorWritesTheSeoTitleAndStampsTheFirstPublish(t *testing.T) {
	client, panel := landingAdmin(t)
	if _, err := db.Table("tbtop_pages").WhereEq("id", 1).Update(client.Context(), db.Values{
		"status": "draft", "published_at": nil,
	}); err != nil {
		t.Fatal(err)
	}
	panel.Page("cms/pages/{page}/edit", admintest.Params{"page": 1}).Form("pageEditor").Fill(admintest.Bag{
		"status":    "published",
		"seo_title": map[string]any{"en": "Meet the team"},
	}).Submit().AssertHasNoErrors()

	if seo := column(t, client, "tbtop_pages", "seo", "id", 1).(map[string]any); seo["title"].(map[string]any)["en"] != "Meet the team" {
		t.Errorf("seo = %v", seo)
	}
	if title := column(t, client, "tbtop_pages", "title", "id", 1).(map[string]any); title["en"] != "About us" {
		t.Errorf("the title column has no field and must be kept: %v", title)
	}
	if v := column(t, client, "tbtop_pages", "published_at", "id", 1); v == nil {
		t.Error("the first publish must stamp published_at")
	}
	if v := column(t, client, "tbtop_pages", "lock_version", "id", 1); v != int64(1) {
		t.Errorf("lock_version = %v", v)
	}
}

func TestASystemPageKeepsItsStatus(t *testing.T) {
	client, panel := landingAdmin(t)
	if _, err := db.Table("tbtop_pages").WhereEq("id", 1).Update(client.Context(), db.Values{"is_system": true}); err != nil {
		t.Fatal(err)
	}
	panel.Page("cms/pages/{page}/edit", admintest.Params{"page": 1}).Form("pageEditor").
		Fill(admintest.Bag{"status": "draft"}).Submit().AssertHasNoErrors()
	if v := column(t, client, "tbtop_pages", "status", "id", 1); v != "published" {
		t.Errorf("status = %v", v)
	}
}

func TestAnAnyLocaleRedirectIsCheckedInEveryLocale(t *testing.T) {
	client, panel := landingAdmin(t)
	create := func(from, to string) *admintest.Result {
		return panel.Page("cms/redirects").OpenAction("redirectCreate").
			Fill(admintest.Bag{"from_path": from, "to_path": to, "locale": "all", "status_code": "301"}).
			CallAction("redirectCreateSave")
	}
	// pro-nas is the page's uk path.
	create("pro-nas", "/elsewhere").AssertHalted("A page already exists at this path.")

	// A locale with redirects but no language row still has its chain checked.
	if err := db.Table("tbtop_redirects").Insert(client.Context(), db.Values{
		"locale": "de", "from_path": "b", "to_path": "a", "status_code": 301, "is_auto": false,
	}); err != nil {
		t.Fatal(err)
	}
	create("a", "b").AssertHalted("This redirect would create a loop.")
}

func TestEditingARedirectDeletedMeanwhileIsNotFound(t *testing.T) {
	client, panel := landingAdmin(t)
	if err := db.Table("tbtop_redirects").Insert(client.Context(), db.Values{
		"from_path": "old", "to_path": "new", "status_code": 301, "is_auto": false,
	}); err != nil {
		t.Fatal(err)
	}
	modal := panel.Page("cms/redirects").Table("cms_redirects").Fetch().OpenRowAction("redirectEdit", 1)
	if _, err := db.Table("tbtop_redirects").Delete(client.Context()); err != nil {
		t.Fatal(err)
	}
	modal.CallAction("redirectEditSave").AssertStatus(404)
	if n, _ := db.Table("tbtop_redirects").Count(client.Context()); n != 0 {
		t.Errorf("%d redirects", n)
	}
}

// The public API says so too: saving over an id no redirect has is
// cms.ErrNotFound, before any check of the input.
func TestSaveRedirectOverAMissingIDIsErrNotFound(t *testing.T) {
	client, _ := landingAdmin(t)
	site := cms.From(client.Context())
	_, err := site.SaveRedirect(client.Context(), cms.RedirectInput{From: "old", To: "new", Status: 301}, 42)
	if !errors.Is(err, cms.ErrNotFound) {
		t.Fatalf("err = %v, want cms.ErrNotFound", err)
	}
	if _, err := site.SaveRedirect(client.Context(), cms.RedirectInput{}, 42); !errors.Is(err, cms.ErrNotFound) {
		t.Errorf("an empty input over a missing id = %v, want cms.ErrNotFound", err)
	}
}

// Setting a lead back to new leaves the page: opening it again would mark it
// read at once.
func TestALeadSetBackToNewStaysNew(t *testing.T) {
	client, panel := landingAdmin(t)
	insertSubmission(t, client, 1, `{"name":"Ada"}`, `["name"]`)
	page := panel.Page("cms/submissions/{submission}", admintest.Params{"submission": 1}).AssertOK()
	page.CallAction("lead_new").AssertRedirect(panel.Page("cms/submissions").URL())
	if got := column(t, client, "tbtop_form_submissions", "lead_status", "id", 1); got != "new" {
		t.Errorf("lead_status = %v, want new", got)
	}
}

func TestTheInboxFiltersByDeliveryAndLocale(t *testing.T) {
	client, panel := landingAdmin(t)
	insertSubmission(t, client, 1, `{"name":"Ada"}`, `["name"]`)
	insertSubmission(t, client, 1, `{"name":"Bo"}`, `["name"]`)
	if _, err := db.Table("tbtop_form_submissions").WhereEq("id", 2).Update(client.Context(), db.Values{"status": "failed", "locale": "uk"}); err != nil {
		t.Fatal(err)
	}
	panel.Page("cms/submissions").Table("cms_submissions").Filter("status", "failed").Fetch().AssertCanSeeRecords(2).AssertCountRecords(1)
	panel.Page("cms/submissions").Table("cms_submissions").Filter("locale", "en").Fetch().AssertCanSeeRecords(1).AssertCountRecords(1)
}

func TestTheDashboardIsThePanelHome(t *testing.T) {
	client, panel := blogAdmin(t)
	insertSubmission(t, client, 10, `{"name":"Ada"}`, `["name"]`)
	client.WithoutRedirects().Get("/admin").AssertRedirect("/admin/dashboard")
	body := panel.Page("dashboard").AssertOK().AssertTitle("Dashboard").Response().Body
	for _, want := range []string{"5 published · 1 draft", "needs review", "Recently updated pages", "Latest submissions", "tbtop cms (Go) version"} {
		if !strings.Contains(body, want) {
			t.Errorf("the dashboard lacks %q", want)
		}
	}
}

// A System tile's poll answers its sparkline with the new sample, so the
// history moves between reloads (PHP resends it from the cache).
func TestASystemTilesPollMovesItsSparkline(t *testing.T) {
	client, _ := blogAdmin(t)
	length := func() int {
		got := status(t, client.GetJSON("/admin/dashboard/data/CPU%20load"), 200)
		line, _ := got["data"].(map[string]any)["sparkline"].([]any)

		return len(line)
	}
	first := length()
	if second := length(); second != first+1 && second != 30 {
		t.Errorf("sparkline %d then %d samples, want one more", first, second)
	}
}

// As PHP's Languages::adminActive(): the default language is listed only
// while it is admin-active.
func TestTheInboxLocaleFilterListsOnlyAdminActiveLanguages(t *testing.T) {
	client, panel := landingAdmin(t)
	if _, err := db.Table("tbtop_languages").WhereEq("locale", "en").Update(client.Context(), db.Values{"is_admin_active": false}); err != nil {
		t.Fatal(err)
	}
	staleContent(t, client)
	body := panel.Page("cms/submissions").AssertOK().Response().Body
	want := `"name":"locale","options":{"label":"Locale","options":[{"label":"Українська","value":"uk"}]}`
	if !strings.Contains(body, want) {
		t.Errorf("the locale filter must list uk alone, page: %.300s", body[strings.Index(body, `"name":"locale"`):])
	}
}

// An inactive block's empty required fields do not block the save (PHP
// PrefixedField::rename conditions required on the active flag); an active
// one's still do.
func TestAnInactiveBlocksRequiredFieldsDoNotBlockTheSave(t *testing.T) {
	_, panel := landingAdmin(t)
	edit := func(active bool) *admintest.Result {
		return panel.Page("cms/pages/{page}/edit", admintest.Params{"page": 1}).Form("pageEditor").Fill(admintest.Bag{
			"block_" + hero + "_title":  map[string]any{"en": "", "uk": ""},
			"block_" + hero + "_active": active,
		}).Submit()
	}
	edit(true).AssertHasErrors("block_" + hero + "_title.en")
	edit(false).AssertHasNoErrors()
}

// An added block is saved inactive with an upper-case ULID, as PHP's
// handleAdd: the add saves at once, so an empty block must not go live.
func TestAnAddedBlockStartsInactive(t *testing.T) {
	client, panel := landingAdmin(t)
	panel.Page("cms/pages/{page}/edit", admintest.Params{"page": 1}).CallAction("addBlock_faq").AssertNotified("Block added.")
	content := column(t, client, "tbtop_pages", "content", "id", 1).([]any)
	added := content[len(content)-1].(map[string]any)
	if added["active"] != false {
		t.Errorf("active = %v, want false", added["active"])
	}
	if id, _ := added["id"].(string); len(id) != 26 || id != strings.ToUpper(id) {
		t.Errorf("id = %q, want an upper-case ULID", id)
	}
}

// The block picker names its groups and the stock blocks in the admin's
// language; a host block keeps its own label.
func TestTheBlockPickerSpeaksTheAdminsLanguage(t *testing.T) {
	client, _ := landingAdmin(t)
	panel := admintest.New(t, client.WithSession(map[string]any{"tbtop.locale": "uk"}).Client, "/admin")
	body := panel.Page("cms/pages/{page}/edit", admintest.Params{"page": 1}).AssertOK().Response().Body
	for _, want := range []string{`"title":"Контент"`, `"title":"Форми"`, "Головний банер", "Форма зворотного зв’язку", "Перший екран на всю ширину"} {
		if !strings.Contains(body, want) {
			t.Errorf("the picker lacks %s", want)
		}
	}
	for _, raw := range []string{`"title":"content"`, `"title":"forms"`, "Full-width intro section"} {
		if strings.Contains(body, raw) {
			t.Errorf("the picker shows %s untranslated", raw)
		}
	}
}
