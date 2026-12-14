package tests

import (
	"testing"

	"github.com/DiVotek/tbtop-cms/go/cms"
	"github.com/DiVotek/tbtop/packages/go/admin"

	"demo/bootstrap"
)

// The cms admin needs no client build of the host: the panel serves the
// prebuilt admin client with the cms plugin (its field clients and blocks) on
// top, and the site keeps the host's own build.
func TestTheCmsAdminLoadsItsPluginOnTheDefaultClient(t *testing.T) {
	client, _ := blogAdmin(t)

	client.Get("/admin/cms/pages").AssertOK().
		AssertSee(`<script type="importmap">`).
		AssertSeeInOrder("/vendor/tbtop-cms/assets/plugin-", "/vendor/tbtop-admin/assets/app-").
		AssertDontSee("resources/js/app.tsx")
	client.Get("/").AssertSee(`"component":"Cms/Page"`).AssertDontSee("/vendor/tbtop-cms/")
}

// A host on its own Vite build imports the cms blocks in its entry: the cms
// adds no plugin, which that panel could not load.
func TestAHostClientPanelGetsNoCmsPlugin(t *testing.T) {
	site := cms.New(bootstrap.Config())
	panel := &admin.Panel{Prefix: "/admin", Client: admin.HostClient(), Packages: []admin.Package{site}}
	if err := site.ExtendPanel(panel); err != nil {
		t.Fatal(err)
	}
	if len(panel.ClientPlugins) != 0 {
		t.Fatal("the cms added its plugin to a HostClient panel")
	}
}
