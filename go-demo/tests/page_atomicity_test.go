package tests

import (
	"context"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"demo/bootstrap"

	"github.com/DiVotek/tbtop-cms/go/cms"
	"github.com/DiVotek/tbtop/packages/go/admin/admintest"
	"go.laravel.com/db"
	"go.laravel.com/laraveltest"
)

// failSlugs makes the database refuse the slug writes matching when, as a lost
// connection in the middle of a save would.
func failSlugs(t *testing.T, client *laraveltest.Client, when string) (heal func()) {
	t.Helper()
	if os.Getenv("CMS_TEST_DATABASE_URL") != "" {
		t.Skip("SQLite triggers")
	}
	run := func(sql string) {
		t.Helper()
		if _, err := db.Exec(client.Context(), sql); err != nil {
			t.Fatal(err)
		}
	}
	for _, op := range []string{"insert", "update"} {
		run(fmt.Sprintf(`create trigger lost_%s before %s on tbtop_page_slugs when %s begin select raise(abort, 'connection lost'); end`, op, op, when))
	}

	return func() {
		for _, op := range []string{"insert", "update"} {
			run("drop trigger lost_" + op)
		}
	}
}

// pageTables is every row a page write touches, as text.
func pageTables(t *testing.T, client *laraveltest.Client) string {
	t.Helper()
	var out strings.Builder
	for table, columns := range map[string][]string{
		"tbtop_pages":          {"id", "name", "parent_id", "lock_version", "deleted_at"},
		"tbtop_page_slugs":     {"page_id", "path"},
		"tbtop_page_revisions": {"id"}, "tbtop_redirects": {"id"}, "activity_log": {"id"},
	} {
		for _, column := range columns {
			rows, err := db.Table(table).OrderBy(columns[0]).Pluck[*string](client.Context(), column)
			if err != nil {
				t.Fatal(err)
			}
			fmt.Fprintf(&out, "%s.%s %s\n", table, column, asJSON(rows))
		}
	}

	return sortedLines(out.String())
}

func sortedLines(s string) string {
	lines := strings.Split(s, "\n")
	for i := range lines {
		for j := i + 1; j < len(lines); j++ {
			if lines[j] < lines[i] {
				lines[i], lines[j] = lines[j], lines[i]
			}
		}
	}

	return strings.Join(lines, "\n")
}

// A page write that fails half way leaves nothing: no page without an address,
// no category moved without its articles. The same write goes through after.
func TestAPageWriteIsWholeOrNothing(t *testing.T) {
	type site struct {
		client *laraveltest.Client
		api    *laraveltest.Client
		panel  *admintest.Panel
		cms    *cms.CMS
	}
	rename := map[string]any{"en": "news", "uk": "novyny"}
	for _, tc := range []struct {
		name string
		// when is the slug write that fails; every one by default.
		when    string
		prepare func(t *testing.T, s site)
		write   func(s site)
		path    string
	}{
		{name: "the create form", path: "fresh", write: func(s site) {
			s.panel.Page("cms/pages").OpenAction("pageCreate").Fill(admintest.Bag{
				"name": map[string]any{"en": "Fresh", "uk": "Fresh"}, "slug": map[string]any{"en": "fresh", "uk": "fresh"}, "type": "page",
			}).CallAction("pageCreateSave")
		}},
		{name: "POST pages", path: "fresh", write: func(s site) {
			s.api.PostJSON(api+"/pages", map[string]any{"type": "page", "external_id": "wp-7", "translations": map[string]any{"en": map[string]any{"name": "Fresh"}}})
		}},
		{name: "a copy", path: "blog/first-post-copy", write: func(s site) {
			s.panel.Page("cms/pages").Table("cms_pages").CallRowAction("pageDuplicate", 11)
		}},
		{name: "a source's page", path: "phone-a", write: func(s site) {
			_, _ = s.cms.SourcePages().Ensure(s.client.Context(), phoneA("published"))
		}},
		{name: "a system page", path: "lookup", prepare: func(t *testing.T, s site) {
			s.client.Command("cms:system-pages")
			if _, err := db.Table("tbtop_pages").WhereEq("system_key", "lookup").Delete(s.client.Context()); err != nil {
				t.Fatal(err)
			}
		}, write: func(s site) { s.client.Command("cms:system-pages") }},
		{name: "a category renamed in the editor", when: "new.path like '%second-post%'", path: "news/second-post", write: func(s site) {
			pageEditor(s.panel, 10).Fill(admintest.Bag{"slug": rename}).Submit()
		}},
		{name: "a category renamed by PATCH", when: "new.path like '%second-post%'", path: "news/second-post", write: func(s site) {
			s.api.PatchJSON(api+"/pages/10", map[string]any{"translations": map[string]any{"en": map[string]any{"slug": "news"}}})
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			options := bootstrap.OptionsWith(func(c *cms.Config) {
				c.PageTypes = append(c.PageTypes, item{})
				c.Blocks = append(c.Blocks, itemCard{})
				c.SystemPages = append(c.SystemPages, cms.SystemPage{Key: "lookup", Name: "Lookup", Slug: "lookup"})
			}, nil)
			guest := newTestClient(t, options, testEnv(t), laraveltest.RefreshDatabase)
			seedScenario(t, guest, "blog")
			client := guest.ActingAs(adminUser(t, guest, "admin@example.com"))
			s := site{client, guest.WithToken(goldenToken), admintest.New(t, client.Client, "/admin"), options.Packages[0].(*cms.CMS)}
			if tc.prepare != nil {
				tc.prepare(t, s)
			}
			// What a failed answer looks like is not the point here.
			quietly := func() {
				defer func() { _ = recover() }()
				tc.write(s)
			}
			if tc.when == "" {
				tc.when = "1"
			}
			before := pageTables(t, client)
			heal := failSlugs(t, client, tc.when)
			quietly()
			if after := pageTables(t, client); after != before {
				t.Errorf("the failed write left something behind:\n%s\nwas\n%s", after, before)
			}
			heal()
			quietly()
			if n, err := db.Table("tbtop_page_slugs").WhereEq("locale", "en").WhereLike("path", tc.path+"%", false).Count(client.Context()); err != nil || n == 0 {
				t.Errorf("the write repeated gave no page at %s (%v):\n%s", tc.path, err, pageTables(t, client))
			}
		})
	}
}

// "Share block" from a form that went stale shares nothing.
func TestARefusedShareLeavesNoSharedBlock(t *testing.T) {
	client, panel := landingAdmin(t)
	editor := pageEditor(panel, 1)
	if _, err := db.Table("tbtop_pages").WhereEq("id", 1).Update(client.Context(), db.Values{"lock_version": 77}); err != nil {
		t.Fatal(err)
	}
	func() {
		defer func() { _ = recover() }()
		editor.CallAction("shareBlock_" + hero)
	}()
	if n, err := db.Table("tbtop_shared_blocks").Count(client.Context()); err != nil || n != 0 {
		t.Errorf("%d shared blocks after a refused share (%v)", n, err)
	}
}

// Two categories under each other (two moves that crossed) do not hang a save:
// it is refused, and moving one of them out mends the tree.
func TestALoopInThePageTreeEndsTheSave(t *testing.T) {
	client, _ := blogAdmin(t)
	at := "2026-01-01 00:00:00"
	for _, id := range []int{601, 602} {
		if err := db.Table("tbtop_pages").Insert(client.Context(), db.Values{"id": id, "type": "category", "status": "draft", "name": fmt.Sprintf(`{"en":"C%d"}`, id),
			"is_indexable": true, "is_system": false, "sort_order": 1, "lock_version": 0, "content": "[]", "created_at": at, "updated_at": at}); err != nil {
			t.Fatal(err)
		}
	}
	for id, parent := range map[int]int{601: 602, 602: 601} {
		if _, err := db.Table("tbtop_pages").WhereEq("id", id).Update(client.Context(), db.Values{"parent_id": parent}); err != nil {
			t.Fatal(err)
		}
	}
	as := client.WithToken(issue(t, client, "admin@example.com", "")).WithContext(func(ctx context.Context) context.Context {
		ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
		t.Cleanup(cancel)

		return ctx
	})
	slug := func(s string) map[string]any {
		return map[string]any{"translations": map[string]any{"en": map[string]any{"slug": s}}}
	}
	if body := status(t, as.PatchJSON(api+"/pages/601", slug("x")), 422); !strings.Contains(asJSON(body), "parent_id") {
		t.Errorf("the refusal does not name the parent: %v", body)
	}
	out := slug("x")
	out["parent_id"] = nil
	status(t, as.PatchJSON(api+"/pages/601", out), 200)
	if got := column(t, client, "tbtop_page_slugs", "path", "page_id", 602); got != "x/c602" {
		t.Errorf("the other category is at %v, want x/c602", got)
	}
}
