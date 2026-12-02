package bootstrap

import (
	"github.com/DiVotek/tbtop/packages/go/admin"
	laravel "go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/db"
	"go.laravel.com/db/sqlite"
	"go.laravel.com/inertia"
	"go.laravel.com/web"

	"github.com/DiVotek/tbtop-cms/go/cms"
	"github.com/DiVotek/tbtop-cms/go/cms/blocks"

	"demo/host"
	"demo/resources"
)

// CMS is the demo's cms: the stock blocks, the FAQ block and the landing
// page type with its promo layout.
func CMS() *cms.CMS {
	return cms.New(cms.Config{
		Blocks: []cms.Block{
			cms.WithResolve(blocks.Hero{}),
			cms.WithResolve(blocks.ContactForm{}),
			cms.WithResolve(host.Faq{}),
		},
		PageTypes:      []cms.PageType{host.Landing{}},
		Layouts:        []cms.Layout{host.Promo{}},
		SettingsGroups: []cms.SettingsGroup{host.Shop{}},
	})
}

// Panel is the admin with the cms pages; guests may use it until the demo
// has sign-in.
func Panel(site *cms.CMS) *admin.Panel {
	return site.Admin(&admin.Panel{
		ID: "admin", Prefix: "/admin", Brand: "tbtop cms", AllowGuests: true,
		Locales: []string{"en", "uk"}, Locale: "en", ContentLocales: []string{"en", "uk"},
		Driver: admin.SQLDriver{},
	})
}

func Options() laravel.Options {
	site := CMS()

	return laravel.Options{
		Packages: []laravel.Package{site, admin.New(Panel(site))},
		Middleware: func(m *laravel.Middleware, cfg *config.Config) {
			m.Web.Append(inertia.Middleware{Version: func(*web.Request) string { return "" }})
		},
		Views:   resources.Views,
		Drivers: []db.Driver{sqlite.Driver},
	}
}
