package tests

import (
	"strings"
	"testing"
	"time"

	"github.com/DiVotek/tbtop/packages/go/admin"
	"go.laravel.com/db"
	"go.laravel.com/laraveltest"

	"demo/bootstrap"

	"github.com/DiVotek/tbtop-cms/go/cms"
)

// newsroom is a host section type that takes articles, not a category.
type newsroom struct{}

func (newsroom) Key() string                  { return "newsroom" }
func (newsroom) Fields(*admin.S) []admin.Node { return nil }
func (newsroom) AllowedChildren() []string    { return []string{"article"} }
func (newsroom) RequiresParent() bool         { return false }
func (newsroom) MaxDepth() int                { return 1 }

// The API takes any parent whose type allows articles, as PHP asks the
// parent type's allowedChildren(), not only a category.
func TestAnAPIArticleGoesUnderAHostTypeThatAllowsArticles(t *testing.T) {
	client := laraveltest.New(t,
		bootstrap.OptionsWith(func(c *cms.Config) { c.PageTypes = append(c.PageTypes, newsroom{}) }, nil),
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
	if _, err := db.Table("tbtop_pages").WhereEq("id", 10).Update(client.Context(), db.Values{"type": "newsroom"}); err != nil {
		t.Fatal(err)
	}

	created := status(t, client.WithToken(goldenToken).PostJSON(api+"/pages", map[string]any{
		"parent_id": 10, "translations": map[string]any{"en": map[string]any{"name": "Press release"}},
	}), 201)
	if created["type"] != "article" {
		t.Errorf("type = %v, want article", created["type"])
	}
}

// A host type that takes children lists them in its markdown twin, as PHP
// BasePageType::toMarkdown does for every type with allowedChildren.
func TestAHostTypeWithChildrenListsThemInMarkdown(t *testing.T) {
	client := laraveltest.New(t,
		bootstrap.OptionsWith(func(c *cms.Config) { c.PageTypes = append(c.PageTypes, newsroom{}) }, nil),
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
	if _, err := db.Table("tbtop_pages").WhereEq("id", 10).Update(client.Context(), db.Values{"type": "newsroom"}); err != nil {
		t.Fatal(err)
	}

	md := client.Get("/blog.md").AssertOK().Body
	if !strings.Contains(md, "## In this section\n\n- [") {
		t.Errorf("the newsroom's markdown must list its articles:\n%s", md)
	}
}
