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

// topicArticles lists the services tagged with the SEO topic (page 60):
// on the topic itself as its own archive, elsewhere as a sidebar.
type topicArticles struct{}

func (topicArticles) Kind() string               { return "TopicArticles" }
func (topicArticles) Form(*admin.S) []admin.Node { return nil }
func (topicArticles) Resolve(rc *cms.ResolveContext, _ cms.Input) (map[string]any, error) {
	topic := rc.Page
	if topic == nil || topic.ID != 60 {
		topic = rc.LivePage(60)
	}
	all, err := rc.ReferencedByLinks(topic, "topics", "service")
	if err != nil {
		return nil, err
	}
	paged, err := rc.ReferencedByLinksPaged(topic, "topics", cms.Paging{PerPage: 1})
	if err != nil {
		return nil, err
	}
	children, err := rc.ChildrenLinksPaged(rc.LivePage(10), cms.Paging{PerPage: 2, Page: 1})
	if err != nil {
		return nil, err
	}

	return map[string]any{"all": all, "paged": paged, "children": children}, nil
}

// refsClient is the blog with the SEO topic at /seo: services 11, 12 (live),
// 13 (draft) and 14 (published later) pick it; the topic and the blog
// category render TopicArticles.
func refsClient(t *testing.T) *laraveltest.Client {
	t.Helper()
	client := laraveltest.New(t,
		bootstrap.OptionsWith(func(c *cms.Config) { c.Blocks = append(c.Blocks, topicArticles{}) }, nil),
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
	block := `[{"id":"refs","kind":"TopicArticles","active":true,"data":{}}]`
	exec(t, client, func() error {
		ctx := client.Context()
		if _, err := db.Table("tbtop_pages").WhereIn("id", []int64{11, 12, 13, 14}).Update(ctx, db.Values{"subtype": "service", "fields": `{"topics":["60"]}`}); err != nil {
			return err
		}
		_, err := db.Table("tbtop_pages").WhereIn("id", []int64{10, 60}).Update(ctx, db.Values{"content": block})

		return err
	})
	client.Command("cms:page-refs:rebuild").AssertSuccessful()
	staleContent(t, client)

	return client
}

func refsProps(t *testing.T, client *laraveltest.Client, uri string) (block, seo map[string]any) {
	t.Helper()
	props := inertiaProps(t, client, uri)
	elements := props["render"].(map[string]any)["elements"].(map[string]any)
	refs, ok := elements["refs"].(map[string]any)
	if !ok {
		t.Fatalf("%s renders no TopicArticles: %v", uri, props["render"])
	}

	return refs["props"].(map[string]any), props["seo"].(map[string]any)
}

func linkNames(v any) []string {
	var out []string
	for _, item := range v.([]any) {
		out = append(out, item.(map[string]any)["name"].(string))
	}

	return out
}

// The live services that pick the topic, by sort order then name; a draft
// and a page published later stay out.
func TestATopicListsTheLivePagesThatPickIt(t *testing.T) {
	client := refsClient(t)

	block, _ := refsProps(t, client, "/seo")
	if got := strings.Join(linkNames(block["all"]), ", "); got != "First post, Second post" {
		t.Fatalf("referenced by = %s, want First post, Second post", got)
	}
	first := block["all"].([]any)[0].(map[string]any)
	if first["id"] != "11" || first["url"] != "/blog/first-post" {
		t.Fatalf("first link = %v", first)
	}
}

// The topic's own archive pages by ?page=, newest first: page 2 gets a
// ?page=2 canonical, a page past the last is a 404.
func TestATopicArchivePagesByTheQuery(t *testing.T) {
	client := refsClient(t)

	block, seo := refsProps(t, client, "/seo")
	paged := block["paged"].(map[string]any)
	if got := strings.Join(linkNames(paged["items"]), ", "); got != "Second post" {
		t.Fatalf("page 1 = %s, want Second post", got)
	}
	pagination := paged["pagination"].(map[string]any)
	if pagination["page"] != 1.0 || pagination["pages"] != 2.0 || pagination["total"] != 2.0 || pagination["perPage"] != 1.0 {
		t.Fatalf("pagination = %v", pagination)
	}
	if seo["canonical"] != "http://localhost/seo" {
		t.Fatalf("page 1 canonical = %v", seo["canonical"])
	}

	block, seo = refsProps(t, client, "/seo?page=2")
	if got := strings.Join(linkNames(block["paged"].(map[string]any)["items"]), ", "); got != "First post" {
		t.Fatalf("page 2 = %s, want First post", got)
	}
	if seo["canonical"] != "http://localhost/seo?page=2" || seo["ogUrl"] != "http://localhost/seo?page=2" {
		t.Fatalf("page 2 canonical = %v, og:url = %v", seo["canonical"], seo["ogUrl"])
	}

	client.Get("/seo?page=3").AssertStatus(404)
	if res := client.Get("/seo?page=abc"); res.Status != 200 {
		t.Fatalf("?page=abc answered %d, want page 1", res.Status)
	}
}

// Another page's archive (a sidebar on the blog) starts at page 1 whatever
// ?page= says, and leaves the canonical plain; a given page number does too.
func TestASidebarArchiveIgnoresThePageQuery(t *testing.T) {
	client := refsClient(t)

	block, seo := refsProps(t, client, "/blog?page=2")
	if got := strings.Join(linkNames(block["paged"].(map[string]any)["items"]), ", "); got != "Second post" {
		t.Fatalf("sidebar = %s, want page 1 (Second post)", got)
	}
	if seo["canonical"] != "http://localhost/blog" {
		t.Fatalf("canonical = %v, want the plain one", seo["canonical"])
	}
	children := block["children"].(map[string]any)
	if got := strings.Join(linkNames(children["items"]), ", "); got != "Second post, First post" {
		t.Fatalf("children = %s, want the two live articles, newest first", got)
	}
	if total := children["pagination"].(map[string]any)["total"]; total != 2.0 {
		t.Fatalf("children total = %v, want 2", total)
	}
}
