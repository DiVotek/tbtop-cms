package tests

import (
	"os"
	"strings"
	"testing"

	"github.com/DiVotek/tbtop/packages/go/admin/admintest"
	"go.laravel.com/db"
)

// A miss is counted per locale and path, after the redirects; scanner noise
// is not, nor anything while the log is off.
func TestTheSiteRecordsItsMisses(t *testing.T) {
	client := blogClient(t)
	client.Get("/no-such-page").AssertStatus(404)
	client.WithHeader("Referer", "https://example.com/from").Get("/no-such-page").AssertStatus(404)
	client.Get("/uk/no-such-page").AssertStatus(404)
	client.Get("/wp-login.php").AssertStatus(404)

	if got := column(t, client, "tbtop_not_found_hits", "hits", "locale", "en", "path", "no-such-page"); asJSON(got) != "2" {
		t.Errorf("hits = %v", got)
	}
	if got := column(t, client, "tbtop_not_found_hits", "last_referer", "path", "no-such-page", "locale", "en"); got != "https://example.com/from" {
		t.Errorf("referer = %v", got)
	}
	if n, _ := db.Table("tbtop_not_found_hits").Count(client.Context()); n != 2 {
		t.Errorf("%d rows, want en and uk (no scanner noise)", n)
	}

	if err := db.Table("tbtop_settings").Insert(client.Context(), db.Values{"key": "seo.not_found.enabled", "value": "false"}); err != nil {
		t.Fatal(err)
	}
	staleContent(t, client)
	client.Get("/another-miss").AssertStatus(404)
	if n, _ := db.Table("tbtop_not_found_hits").Count(client.Context()); n != 2 {
		t.Errorf("recorded while the log is off: %d rows", n)
	}
}

// cms:not-found:prune keeps the rows seen within the retention.
func TestPruneDropsOldMisses(t *testing.T) {
	client := blogClient(t)
	insertHit(t, client, "en", "old", 1)
	insertHit(t, client, "en", "recent", 1)
	if _, err := db.Table("tbtop_not_found_hits").WhereEq("path", "old").Update(client.Context(), db.Values{"last_seen_at": "2026-01-01 00:00:00"}); err != nil {
		t.Fatal(err)
	}
	if err := db.Table("tbtop_settings").Insert(client.Context(), db.Values{"key": "seo.not_found.retention_days", "value": "3"}); err != nil {
		t.Fatal(err)
	}
	client.Command("cms:not-found:prune").AssertSuccessful().AssertErrorOutputContains("Deleted 1 404 log row older than 3 days.")
	if got := column(t, client, "tbtop_not_found_hits", "path", "id", 2); got != "recent" {
		t.Errorf("the recent row is gone: %v", got)
	}
}

// The 404 log: ignore and unignore, a redirect from a row (which ignores it),
// delete and bulk delete.
func TestThe404LogHandlesItsRows(t *testing.T) {
	client, panel := landingAdmin(t)
	insertHit(t, client, "en", "old-about", 4)
	insertHit(t, client, "en", "gone", 2)
	insertHit(t, client, "en", "spam", 1)
	table := func() *admintest.Table { return panel.Page("cms/not-found").AssertOK().Table("cms_not_found") }

	table().CallRowAction("notFoundIgnore", 2).AssertNotified("Marked as ignored")
	if got := column(t, client, "tbtop_not_found_hits", "is_ignored", "id", 2); asJSON(got) != "1" && got != true {
		t.Errorf("is_ignored = %v", got)
	}
	table().Tab("ignored").CallRowAction("notFoundUnignore", 2).AssertNotified("Marked as active")

	table().OpenRowAction("notFoundCreateRedirect", 1).AssertFormData(admintest.Bag{"from_path": "old-about", "locale": "en", "to_path": "", "status_code": "301"}).
		Fill(admintest.Bag{"to_path": "/about-us"}).CallAction("notFoundCreateRedirectSave").
		AssertNotified("Redirect created and hit marked as handled")
	if got := column(t, client, "tbtop_redirects", "to_path", "from_path", "old-about"); got != "about-us" {
		t.Errorf("redirect to = %v", got)
	}
	if got := column(t, client, "tbtop_not_found_hits", "is_ignored", "id", 1); asJSON(got) != "1" && got != true {
		t.Errorf("the redirected hit is not ignored: %v", got)
	}

	table().CallBulkAction("notFoundBulkDelete", []any{2, 3}).AssertNotified("Deleted 2 rows")
	if n, _ := db.Table("tbtop_not_found_hits").Count(client.Context()); n != 1 {
		t.Errorf("%d rows left", n)
	}
}

// cms:install seeds the languages and the system pages once; cms:doctor
// reports what is missing and exits 1 on an error.
func TestInstallThenDoctor(t *testing.T) {
	client := newClient(t)
	client.Command("cms:doctor").AssertFailed().AssertOutputContains("Owner and default language")
	client.Command("cms:install --skip-migrations").AssertSuccessful().
		AssertErrorOutputContains("Seeded languages: en; created system pages: home, error_4xx, error_5xx.")
	client.Command("cms:install --skip-migrations").AssertSuccessful().AssertErrorOutputContains("Languages and system pages already exist.")
	client.Command("cms:system-pages").AssertSuccessful().AssertErrorOutputContains("All system pages exist.")
	if got := column(t, client, "tbtop_page_slugs", "path", "locale", "en", "page_id", 1); got != "" {
		t.Errorf("home path = %v", got)
	}
	if n, _ := db.Table("tbtop_page_slugs").Count(client.Context()); n != 1 {
		t.Errorf("%d slugs: the error pages take none", n)
	}
	if got := column(t, client, "tbtop_pages", "heading", "system_key", "error_4xx").(map[string]any); got["en"] != "Page not found" {
		t.Errorf("error heading = %v", got)
	}
	client.Get("/").AssertOK()
	// The fresh error page has no blocks: the client shows its heading for a
	// page with no path and an empty root (CmsPage.tsx), so these must hold.
	missing := inertiaProps(t, client, "/no-such-page")
	root := missing["render"].(map[string]any)["elements"].(map[string]any)["$root"].(map[string]any)
	if missing["path"] != nil || missing["page"].(map[string]any)["heading"] != "Page not found" || len(root["children"].([]any)) != 0 {
		t.Errorf("404 props: path %v, page %v, root %v", missing["path"], missing["page"], root)
	}

	adminUser(t, client, "owner@example.com")
	client.Command("cms:doctor").AssertSuccessful().AssertErrorOutputContains("12 ok, 2 warning(s), 0 error(s).").
		AssertOutputContains("[WARN] Scheduler heartbeat: No scheduler heartbeat has been recorded yet.")
	// The cms's scheduled heartbeat is what doctor reads back.
	client.Command("schedule:run").AssertSuccessful()
	res := client.Command("cms:doctor").AssertSuccessful().AssertErrorOutputContains("13 ok, 1 warning(s), 0 error(s).")
	// The tests run on laravel-go's memory sessions, which a real install must not.
	for _, want := range []string{"[OK] Owner and default language", "[OK] System pages", `[WARN] Session driver: The session driver is "memory"`} {
		if !strings.Contains(res.Stdout, want) {
			t.Errorf("doctor lacks %q:\n%s", want, res.Stdout)
		}
	}
}

// A setting PHP casts to false (0, "0", "") turns the log off; null keeps it
// on, as an untouched toggle.
func TestTheLogHonoursAFalsySwitch(t *testing.T) {
	for _, value := range []string{"0", `"0"`, `""`} {
		client := blogClient(t)
		if err := db.Table("tbtop_settings").Insert(client.Context(), db.Values{"key": "seo.not_found.enabled", "value": value}); err != nil {
			t.Fatal(err)
		}
		client.Get("/no-such-page").AssertStatus(404)
		if n, _ := db.Table("tbtop_not_found_hits").Count(client.Context()); n != 0 {
			t.Errorf("enabled=%s: recorded %d rows", value, n)
		}
	}
	client := blogClient(t)
	if err := db.Table("tbtop_settings").Insert(client.Context(), db.Values{"key": "seo.not_found.enabled", "value": "null"}); err != nil {
		t.Fatal(err)
	}
	client.Get("/no-such-page").AssertStatus(404)
	if n, _ := db.Table("tbtop_not_found_hits").Count(client.Context()); n != 1 {
		t.Errorf("enabled=null: %d rows, want 1", n)
	}
}

// A static public/robots.txt fails the doctor (it hides the dynamic one), a
// static llms.txt only warns; a trashed page of an unregistered type warns.
func TestDoctorStaticFilesAndTrashedTypes(t *testing.T) {
	client := newClient(t)
	client.Command("cms:install --skip-migrations").AssertSuccessful()
	adminUser(t, client, "owner@example.com")
	t.Chdir(t.TempDir())
	if err := os.MkdirAll("public", 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile("public/llms.txt", []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	client.Command("cms:doctor").AssertSuccessful().AssertOutputContains("[WARN] Static llms.txt")

	if err := os.WriteFile("public/robots.txt", []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	client.Command("cms:doctor").AssertFailed().AssertOutputContains("[FAIL] Static robots.txt")

	if _, err := db.Table("tbtop_pages").WhereEq("system_key", "error_5xx").Update(client.Context(), db.Values{"type": "gone", "deleted_at": "2026-01-01 00:00:00"}); err != nil {
		t.Fatal(err)
	}
	client.Command("cms:doctor").AssertOutputContains("gone")
}

// A 404 row shows Ignore while active and Unignore once ignored, whatever
// the driver reads the flag as (SQLite reads 0/1).
func TestA404RowOffersOnlyTheActionThatChangesIt(t *testing.T) {
	client, panel := landingAdmin(t)
	client.Get("/gone").AssertStatus(404)
	page := panel.Page("cms/not-found").AssertOK()
	hidden := func(action string, row admintest.Bag) bool {
		cond, ok := findHiddenIf(page.Response().JSON, action)
		if !ok {
			t.Fatalf("no hiddenIf on %s", action)
		}

		return evalCond(cond, row)
	}
	active := page.Table("cms_not_found").Fetch().Rows()
	if len(active) != 1 || hidden("notFoundIgnore", active[0]) || !hidden("notFoundUnignore", active[0]) {
		t.Errorf("an active row: ignore hidden %v, unignore hidden %v", hidden("notFoundIgnore", active[0]), hidden("notFoundUnignore", active[0]))
	}
	page.Table("cms_not_found").CallRowAction("notFoundIgnore", 1).AssertNotified("Marked as ignored")
	ignored := panel.Page("cms/not-found").Table("cms_not_found").Tab("ignored").Fetch().Rows()
	if len(ignored) != 1 || !hidden("notFoundIgnore", ignored[0]) || hidden("notFoundUnignore", ignored[0]) {
		t.Errorf("an ignored row (%v): ignore hidden %v, unignore hidden %v", ignored, hidden("notFoundIgnore", ignored[0]), hidden("notFoundUnignore", ignored[0]))
	}
}

// findHiddenIf is the hiddenIf of the node named name in a page tree.
func findHiddenIf(tree any, name string) (map[string]any, bool) {
	switch v := tree.(type) {
	case map[string]any:
		if v["name"] == name {
			for _, holder := range []any{v, v["meta"], v["options"]} {
				if m, ok := holder.(map[string]any); ok {
					if cond, ok := m["hiddenIf"].(map[string]any); ok {
						return cond, true
					}
				}
			}
		}
		for _, child := range v {
			if cond, ok := findHiddenIf(child, name); ok {
				return cond, true
			}
		}
	case []any:
		for _, child := range v {
			if cond, ok := findHiddenIf(child, name); ok {
				return cond, true
			}
		}
	}

	return nil, false
}

// evalCond evaluates eq, truthy and not as the client does (JS semantics).
func evalCond(cond map[string]any, row admintest.Bag) bool {
	switch cond["op"] {
	case "not":
		return !evalCond(cond["cond"].(map[string]any), row)
	case "truthy":
		switch v := row[cond["field"].(string)].(type) {
		case nil:
			return false
		case bool:
			return v
		case float64:
			return v != 0
		case string:
			return v != ""
		}

		return true
	case "eq":
		return row[cond["field"].(string)] == cond["value"]
	}

	return false
}
