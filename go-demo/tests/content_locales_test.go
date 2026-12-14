package tests

import (
	"slices"
	"testing"

	"github.com/DiVotek/tbtop/packages/go/admin/admintest"
	"go.laravel.com/db"
	"go.laravel.com/laraveltest"
)

// adminContentLocales are the editor's content locales and default as a page
// of the panel hands them to the client.
func adminContentLocales(t *testing.T, client *laraveltest.Client, uri string) ([]any, any) {
	t.Helper()
	props := inertiaProps(t, client, uri)
	if _, failed := props["status"]; failed {
		t.Fatalf("%s: error page %v", uri, props["status"])
	}
	shared, _ := props["tbtop"].(map[string]any)
	locales, _ := shared["contentLocales"].([]any)

	return locales, shared["defaultContentLocale"]
}

func setLanguage(t *testing.T, client *laraveltest.Client, locale string, values db.Values) {
	t.Helper()
	exec(t, client, func() error {
		_, err := db.Table("tbtop_languages").WhereEq("locale", locale).Update(client.Context(), values)
		return err
	})
	// A raw write: the cached languages wait for a cms write, as in PHP.
	staleContent(t, client)
}

// The content locales follow Settings → Languages on every request, as PHP
// SyncContentLocales: a language turned on reaches the editor without a
// restart, turned off it leaves the stored translation alone, the default
// moves the required locale, and no admin-active language keeps the panel's
// own ContentLocales.
func TestTheEditorsContentLocalesFollowTheLanguagesTable(t *testing.T) {
	client, panel := blogAdmin(t)
	const edit = "/admin/cms/pages/11/edit"
	exec(t, client, func() error {
		return db.Table("tbtop_languages").Insert(client.Context(), db.Values{
			"name": "Deutsch", "locale": "de", "is_default": false, "is_admin_active": true, "is_frontend_active": true,
			"sort_order": 9, "created_at": "2026-12-03 00:00:00", "updated_at": "2026-12-03 00:00:00",
		})
	})
	staleContent(t, client)
	if locales, def := adminContentLocales(t, client, edit); !slices.Equal(locales, []any{"en", "uk", "de"}) || def != "en" {
		t.Fatalf("contentLocales = %v, default %v", locales, def)
	}
	pageEditor(panel, 11).Form("pageEditor").Fill(admintest.Bag{
		"name": map[string]any{"en": "First post", "uk": "Перший", "de": "Erster Beitrag"},
	}).Submit().AssertHasNoErrors()

	setLanguage(t, client, "de", db.Values{"is_admin_active": false})
	if locales, _ := adminContentLocales(t, client, edit); slices.Contains(locales, any("de")) {
		t.Fatalf("an inactive language is still edited: %v", locales)
	}
	pageEditor(panel, 11).Form("pageEditor").Fill(admintest.Bag{
		"name": map[string]any{"en": "First post!", "uk": "Перший"},
	}).Submit().AssertHasNoErrors()
	name, _ := column(t, client, "tbtop_pages", "name", "id", 11).(map[string]any)
	if name["en"] != "First post!" || name["de"] != "Erster Beitrag" {
		t.Fatalf("name = %v", name)
	}

	// Not only a page: every translatable field keeps the inactive locale.
	panel.Page("cms/seo-settings").Form("seoSettings").Fill(admintest.Bag{
		"seo_title_template": map[string]any{"en": "{title} | Blog", "uk": "{title} | Блог", "de": "{title} | Blog DE"},
	}).Submit().AssertHasNoErrors()
	if v, _ := column(t, client, "tbtop_settings", "value", "key", "seo.title_template").(map[string]any); v["de"] != "{title} | Blog DE" {
		t.Errorf("seo.title_template = %v", v)
	}

	setLanguage(t, client, "en", db.Values{"is_default": false})
	setLanguage(t, client, "uk", db.Values{"is_default": true})
	for _, uri := range []string{edit, "/admin/cms/layouts", "/admin/cms/collections", "/admin/cms/site-settings", "/admin/cms/seo-settings"} {
		if _, def := adminContentLocales(t, client, uri); def != "uk" {
			t.Errorf("%s: defaultContentLocale = %v", uri, def)
		}
	}
	pageEditor(panel, 11).Form("pageEditor").Fill(admintest.Bag{
		"name": map[string]any{"en": "First post", "uk": ""},
	}).Submit().AssertHasErrors("name.uk")

	exec(t, client, func() error {
		_, err := db.Table("tbtop_languages").Update(client.Context(), db.Values{"is_admin_active": false})
		return err
	})
	staleContent(t, client)
	if locales, _ := adminContentLocales(t, client, edit); !slices.Equal(locales, []any{"en"}) {
		t.Errorf("an empty languages list: contentLocales = %v, want the panel's", locales)
	}
}
