package bootstrap

import (
	"context"
	"os"

	"github.com/DiVotek/tbtop/packages/go/admin"
	"github.com/DiVotek/tbtop/packages/go/admin/mcp"
	laravel "go.laravel.com"
	"go.laravel.com/auth"
	"go.laravel.com/config"
	"go.laravel.com/db"
	"go.laravel.com/db/mysql"
	"go.laravel.com/db/postgres"
	"go.laravel.com/db/sqlite"
	"go.laravel.com/inertia"
	"go.laravel.com/routing"
	"go.laravel.com/web"

	"github.com/DiVotek/tbtop-cms/go/cms"
	"github.com/DiVotek/tbtop-cms/go/cms/blocks"

	"demo/database"
	"demo/handlers"
	"demo/host"
	"demo/lang"
	"demo/models"
	"demo/resources"
)

// CMS is the demo's cms: the stock blocks, the FAQ block and the landing
// page type with its promo layout.
func CMS() *cms.CMS { return cms.New(Config()) }

// Config is the demo cms's config.
func Config() cms.Config {
	return cms.Config{
		API: cms.APIConfig{Enabled: true},
		SiteCode: cms.SiteCodeConfig{
			Enabled:    true,
			SSR:        ssrBundle,
			TypeScript: os.Getenv("CMS_TSC"),
			Data:       host.SiteData(),
			Actions:    host.SiteActions(),
			Modules:    []cms.SiteModule{{Name: "@site/ui", Types: host.UITypes}},
		},
		Blocks: []cms.Block{
			blocks.Hero{},
			blocks.ContactForm{},
			host.Faq{},
			host.Callback{},
			host.Survey{},
			host.ServiceOrder{},
			host.Testimonials{},
			host.ProductGrid{},
			host.Accessories{},
			host.Spotlight{},
			host.Related{},
		},
		FieldTypes:     []cms.FieldType{host.ProductPick{}},
		PageTypes:      append(cms.DefaultPageTypes(), host.Landing{}, host.Service{}, host.Services{}, host.Topic{}),
		SchemaTypes:    append(cms.DefaultSchemaTypes(), host.ServiceSchema{}),
		Layouts:        []cms.Layout{host.Promo{}},
		SettingsGroups: []cms.SettingsGroup{host.Shop{}},
		Collections:    []cms.Collection{host.Reviews{}},
		Lang:           map[string]cms.Lang{"en": lang.EN, "uk": lang.UK},
		Backup:         &cms.BackupConfig{},
	}
}

// Panel is the admin with the cms pages, behind the host's sign-in.
func Panel(site *cms.CMS) *admin.Panel {
	return &admin.Panel{
		ID: "admin", Prefix: "/admin", Brand: "tbtop cms", LoginPath: "/admin/login",
		User:    func(r *web.Request) any { return userOrNil(r) },
		Logout:  auth.Logout,
		Locales: []string{"en", "uk"}, Locale: "en",
		Driver:   admin.SQLDriver{},
		Packages: []admin.Package{site},
	}
}

func Options() laravel.Options { return OptionsWith(nil, nil) }

// OptionsWith is the demo with its cms config and its panel changed (nil
// keeps one as it is), for a test of another setup such as Config.Roles.
func OptionsWith(withCMS func(*cms.Config), withPanel func(*admin.Panel)) laravel.Options {
	cfg := Config()
	if withCMS != nil {
		withCMS(&cfg)
	}
	site := cms.New(cfg)
	full := Panel(site)
	if withPanel != nil {
		withPanel(full)
	}

	return laravel.Options{
		Packages: []laravel.Package{site, admin.New(full), mcp.New(full, site.MCP(models.UserByID, mcp.Config{
			WithUser: func(ctx context.Context, user any) context.Context { return auth.WithUser(ctx, user.(*models.User)) },
		}))},
		Configure: func(cfg *config.Config, env *config.Env) {
			// Sessions live in the database unless the host picks a store:
			// a cookie session would outlive sign-out in a copied cookie.
			if _, set := env.Lookup("SESSION_DRIVER"); !set {
				cfg.Session.Driver = "database"
			}
			// The demo has no queue worker: a submission's notifications go
			// out in the request unless the host picks a connection.
			if _, set := env.Lookup("QUEUE_CONNECTION"); !set {
				cfg.Queue.Default = "sync"
			}
		},
		Middleware: func(m *laravel.Middleware, cfg *config.Config) {
			m.Web.Append(auth.Session[models.User]{})
			m.Web.Append(inertia.Middleware{Version: func(*web.Request) string { return "" }})
		},
		Routes:     laravel.Routes{Web: hostRoutes},
		Migrations: database.Migrations,
		Seeders:    database.Seeders,
		Views:      resources.Views,
		Drivers:    []db.Driver{sqlite.Driver, mysql.Driver, postgres.Driver},
	}
}

// userOrNil keeps a nil *User a nil any, so the panel sees a guest.
func userOrNil(r *web.Request) any {
	if u := models.CurrentUser(r.Context()); u != nil {
		return u
	}

	return nil
}

// hostRoutes is the host's sign-in; StoreLogin limits failures per email.
func hostRoutes(route *routing.Router, _ *config.Config) {
	route.Prefix("/admin").Middleware(auth.RedirectIfAuthenticated{}).Group(func(route *routing.Router) {
		route.Get("/login", handlers.ShowLogin).Name("login")
		route.Post("/login", handlers.StoreLogin)
	})
}
