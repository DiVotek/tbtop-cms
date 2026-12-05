package tests

import (
	"testing"

	"github.com/DiVotek/tbtop-cms/go/cms"
	"github.com/DiVotek/tbtop/packages/go/admin"

	"demo/bootstrap"
)

// The cms admin needs no client build of the host: the panel serves the cms
// bundle (the admin client with the cms field clients and blocks), and the
// site keeps the host's own build.
func TestTheCmsAdminServesItsOwnClient(t *testing.T) {
	client, _ := blogAdmin(t)

	client.Get("/admin/cms/pages").AssertOK().
		AssertSee("/vendor/tbtop-cms/assets/client-").
		AssertDontSee("/vendor/tbtop-admin/").
		AssertDontSee("resources/js/app.tsx")
	client.Get("/").AssertSee(`"component":"Cms/Page"`).AssertDontSee("/vendor/tbtop-cms/")
	if got := cms.AdminClient().Version(); got == "" {
		t.Fatal("the cms client has no version")
	}
}

// A host that set its own client keeps it: the cms only fills an empty one.
func TestAHostClientWinsOverTheCmsClient(t *testing.T) {
	site := cms.New(bootstrap.Config())
	panel := &admin.Panel{Prefix: "/admin", Client: admin.HostClient(), Packages: []admin.Package{site}}
	if err := site.ExtendPanel(panel); err != nil {
		t.Fatal(err)
	}
	if !panel.Client.IsHost() {
		t.Fatal("the cms replaced the host's client")
	}
}
