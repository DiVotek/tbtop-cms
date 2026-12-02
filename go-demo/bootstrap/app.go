package bootstrap

import (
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
		PageTypes: []cms.PageType{host.Landing{}},
		Layouts:   []cms.Layout{host.Promo{}},
	})
}

func Options() laravel.Options {
	return laravel.Options{
		Packages: []laravel.Package{CMS()},
		Middleware: func(m *laravel.Middleware, cfg *config.Config) {
			m.Web.Append(inertia.Middleware{Version: func(*web.Request) string { return "" }})
		},
		Views:   resources.Views,
		Drivers: []db.Driver{sqlite.Driver},
	}
}
