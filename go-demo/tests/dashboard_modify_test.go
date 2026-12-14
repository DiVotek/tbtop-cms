package tests

import (
	"strings"
	"testing"

	"github.com/DiVotek/tbtop/packages/go/admin"
	"github.com/DiVotek/tbtop/packages/go/admin/admintest"
	"go.laravel.com/laraveltest"

	"demo/bootstrap"
)

// A host puts its own tiles on the cms dashboard with panel.Modify, around
// the keys the dashboard documents, without a slot in the cms.
func TestAHostAddsTilesToTheDashboard(t *testing.T) {
	client := newTestClient(t, bootstrap.OptionsWith(nil, func(p *admin.Panel) {
		p.Modify("cms.dashboard", func(page *admin.Page) {
			page.EditView(func(s *admin.S, _ *admin.PageCtx, v *admin.View) error {
				v.Prepend(s.DisplayText("host tiles"))
				v.Node("recent").After(s.DisplayText("host after recent"))
				v.Section("system").Remove()

				return nil
			})
		})
	}), testEnv(t), laraveltest.RefreshDatabase)
	seedScenario(t, client, "landing")
	client = client.ActingAs(adminUser(t, client, "editor@example.com"))

	body := admintest.New(t, client.Client, "/admin").Page("dashboard").AssertOK().Response().Body
	first, recent, after := strings.Index(body, "host tiles"), strings.Index(body, "dashboardRecentPages"), strings.Index(body, "host after recent")
	if first < 0 || recent < first || after < recent {
		t.Fatalf("tiles at %d, recent at %d, after-recent at %d", first, recent, after)
	}
	if strings.Contains(body, "Versions") {
		t.Fatal("the removed system section still renders")
	}

}
