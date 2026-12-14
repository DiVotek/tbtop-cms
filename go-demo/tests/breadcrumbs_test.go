package tests

import (
	"strings"
	"testing"

	"github.com/DiVotek/tbtop/packages/go/admin"
	"go.laravel.com/laraveltest"

	"demo/bootstrap"

	"github.com/DiVotek/tbtop-cms/go/cms"
)

// deal is a page type kept at the root for a short URL whose trail goes
// through the blog page (10), as a shop's product goes through its
// category.
type deal struct{}

func (deal) Key() string                  { return "deal" }
func (deal) Label() string                { return "Deal" }
func (deal) Fields(*admin.S) []admin.Node { return nil }
func (deal) AllowedChildren() []string    { return []string{"deal"} }
func (deal) RequiresParent() bool         { return false }
func (deal) MaxDepth() int                { return 2 }
func (deal) BreadcrumbParent(_ *cms.ResolveContext, page *cms.PageRow) (int64, bool, error) {
	return 10, page.ParentID == nil, nil
}

// A page type names the page its trail goes up through; the trail goes on
// from there, and a child page of it goes the same way.
func TestAPageTypeNamesItsBreadcrumbParent(t *testing.T) {
	opts := bootstrap.OptionsWith(func(c *cms.Config) { c.PageTypes = append(c.PageTypes, deal{}) }, nil)
	site := opts.Packages[0].(*cms.CMS)
	client := newTestClient(t, opts, testEnv(t), laraveltest.RefreshDatabase)
	seedScenario(t, client, "blog")
	ctx, pages := client.Context(), site.Pages()
	publish := func(body map[string]any) int64 {
		t.Helper()
		made, err := pages.Create(ctx, body)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := pages.Publish(ctx, made.ID); err != nil {
			t.Fatal(err)
		}

		return made.ID
	}
	id := publish(map[string]any{"type": "deal", "translations": map[string]any{
		"en": map[string]any{"name": "Deal", "slug": "deal"}, "uk": map[string]any{"name": "Угода"},
	}})
	publish(map[string]any{"type": "deal", "parent_id": id, "translations": map[string]any{
		"en": map[string]any{"name": "Terms", "slug": "terms"}, "uk": map[string]any{"name": "Умови"},
	}})

	for uri, want := range map[string]string{
		"/deal":       "Home / Blog / Deal",
		"/deal/terms": "Home / Blog / Deal / Terms",
	} {
		var labels []string
		for _, crumb := range inertiaProps(t, client, uri)["breadcrumbs"].([]any) {
			labels = append(labels, crumb.(map[string]any)["label"].(string))
		}
		if got := strings.Join(labels, " / "); got != want {
			t.Errorf("%s: trail = %s, want %s", uri, got, want)
		}
	}
}
