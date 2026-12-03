package tests

import (
	"strings"
	"testing"
	"time"

	"github.com/DiVotek/tbtop/packages/go/admin"
	"go.laravel.com/db"
	"go.laravel.com/laraveltest"

	"github.com/DiVotek/tbtop-cms/go/cms"

	"demo/bootstrap"
)

// pageLists renders the unpaged lists a menu or a grid reads.
type pageLists struct{}

func (pageLists) Kind() string               { return "PageLists" }
func (pageLists) Form(*admin.S) []admin.Node { return nil }
func (pageLists) Resolve(rc *cms.ResolveContext, _ cms.Input) (map[string]any, error) {
	blog := rc.LivePage(10)
	out := map[string]any{}
	lists := map[string]func() ([]cms.PageRef, error){
		"children":        func() ([]cms.PageRef, error) { return rc.ChildrenLinks(blog) },
		"serviceChildren": func() ([]cms.PageRef, error) { return rc.ChildrenLinks(blog, "service") },
		"articles":        func() ([]cms.PageRef, error) { return rc.PagesOfLinks("article") },
		"servicesTopics":  func() ([]cms.PageRef, error) { return rc.PagesOfLinks("service", "topic") },
		"none":            func() ([]cms.PageRef, error) { return rc.PagesOfLinks() },
		"nilChildren":     func() ([]cms.PageRef, error) { return rc.ChildrenLinks(nil) },
	}
	for key, list := range lists {
		links, err := list()
		if err != nil {
			return nil, err
		}
		out[key] = links
	}
	pages, err := rc.Children(blog)
	if err != nil {
		return nil, err
	}
	out["childCount"] = len(pages)

	return out, nil
}

// listsClient is the blog: articles 11 and 12 live, 13 a draft, 14 published
// later; 12 sorts first, 11 is a service; the SEO topic (60) sits at the
// root. The home page renders PageLists.
func listsClient(t *testing.T) *laraveltest.Client {
	t.Helper()
	client := laraveltest.New(t,
		bootstrap.OptionsWith(func(c *cms.Config) { c.Blocks = append(c.Blocks, pageLists{}) }, nil),
		laraveltest.Env(map[string]string{
			"APP_ENV": "testing", "DATABASE_URL": "sqlite:storage/testing.sqlite", "APP_URL": "http://localhost",
			"APP_DEBUG": "false", "CACHE_STORE": "memory", "SESSION_DRIVER": "memory",
		}),
		laraveltest.RefreshDatabase,
	)
	var input goldenInput
	readJSON(t, fixtures+"/blog/input.json", &input)
	now, _ := time.Parse(time.RFC3339, input.Now)
	client.TravelTo(now)
	seed(t, client, input)
	addTopic(t, client)
	exec(t, client, func() error {
		ctx := client.Context()
		if _, err := db.Table("tbtop_pages").WhereEq("id", 11).Update(ctx, db.Values{"subtype": "service"}); err != nil {
			return err
		}
		if _, err := db.Table("tbtop_pages").WhereEq("id", 12).Update(ctx, db.Values{"sort_order": -1}); err != nil {
			return err
		}
		_, err := db.Table("tbtop_pages").WhereEq("id", 1).Update(ctx, db.Values{"content": `[{"id":"lists","kind":"PageLists","active":true,"data":{}}]`})

		return err
	})
	staleContent(t, client)

	return client
}

// A page's live children and the live pages of some types, unpaged: by sort
// order, then name; a draft and a page published later stay out; a type
// matches a page's type or its subtype.
func TestChildrenAndPagesOfListTheLivePages(t *testing.T) {
	client := listsClient(t)
	elements := inertiaProps(t, client, "/")["render"].(map[string]any)["elements"].(map[string]any)
	props := elements["lists"].(map[string]any)["props"].(map[string]any)

	for key, want := range map[string]string{
		"children":        "Second post, First post",
		"serviceChildren": "First post",
		"articles":        "Second post, First post",
		"servicesTopics":  "First post, SEO",
		"none":            "",
		"nilChildren":     "",
	} {
		if got := strings.Join(linkNames(props[key]), ", "); got != want {
			t.Errorf("%s = %q, want %q", key, got, want)
		}
	}
	if props["childCount"] != 2.0 {
		t.Errorf("Children = %v pages, want 2", props["childCount"])
	}
	first := props["children"].([]any)[1].(map[string]any)
	if first["id"] != "11" || first["url"] != "/blog/first-post" {
		t.Errorf("a child link = %v", first)
	}
}
