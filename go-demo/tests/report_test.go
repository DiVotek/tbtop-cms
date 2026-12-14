package tests

import (
	"context"
	"errors"
	"net/http"
	"sync"
	"testing"

	"github.com/DiVotek/tbtop/packages/go/admin"
	"go.laravel.com/db"
	"go.laravel.com/laraveltest"
	"go.laravel.com/log"
	"go.laravel.com/web"

	"github.com/DiVotek/tbtop-cms/go/cms"

	"demo/bootstrap"
)

var errRelatedDown = errors.New("related posts are unreachable")

// relatedPosts is a block whose Resolve fails, as a lookup that is down would.
type relatedPosts struct{}

func (relatedPosts) Kind() string               { return "RelatedPosts" }
func (relatedPosts) Form(*admin.S) []admin.Node { return nil }
func (relatedPosts) Resolve(*cms.ResolveContext, cms.Input) (map[string]any, error) {
	return nil, errRelatedDown
}

// A block that fails to resolve leaves the page rendering without it, and
// reaches the app's Errors.Report hook (where a host forwards it to Sentry)
// with the page and the block on the context.
func TestFailedBlockReachesTheReportHook(t *testing.T) {
	var mu sync.Mutex
	tags := map[string]string{}
	options := bootstrap.OptionsWith(func(c *cms.Config) { c.Blocks = append(c.Blocks, relatedPosts{}) }, nil)
	options.Errors = web.Errors{Report: func(ctx context.Context, err error) {
		if !errors.Is(err, errRelatedDown) {
			return
		}
		mu.Lock()
		defer mu.Unlock()
		for _, attr := range log.Attrs(ctx) {
			tags[attr.Key] = attr.Value.String()
		}
	}}
	client := newTestClient(t, options, testEnv(t), laraveltest.RefreshDatabase)
	seedScenario(t, client, "landing")
	exec(t, client, func() error {
		_, err := db.Table("tbtop_pages").WhereEq("id", 1).Update(client.Context(), db.Values{
			"content": `[{"id":"related","kind":"RelatedPosts","active":true,"data":{}}]`,
		})

		return err
	})
	staleContent(t, client)

	client.Get("/about-us").AssertStatus(http.StatusOK)

	client.AssertReported(errRelatedDown)
	mu.Lock()
	defer mu.Unlock()
	want := map[string]string{"cms.page.id": "1", "cms.block.kind": "RelatedPosts", "cms.block.id": "related", "cms.locale": "en"}
	for key, value := range want {
		if tags[key] != value {
			t.Errorf("the report's %s = %q, want %q (all: %v)", key, tags[key], value, tags)
		}
	}
}
