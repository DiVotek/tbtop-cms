package tests

import (
	"testing"

	"github.com/DiVotek/tbtop/packages/go/admin/admintest"
	"go.laravel.com/db"
)

// A page name holds a translation for a locale the site no longer has: the
// editor still saves, and the stored translation stays (PHP: the rule is
// plain array, spatie's setTranslations overlays the submitted locales).
func TestAPageSavesWithATranslationForALocaleTheSiteNoLongerHas(t *testing.T) {
	client, panel := blogAdmin(t)
	exec(t, client, func() error {
		_, err := db.Table("tbtop_pages").WhereEq("id", 11).Update(client.Context(), db.Values{
			"name": `{"en":"First post","de":"Erster Beitrag"}`,
		})
		return err
	})
	pageEditor(panel, 11).Form("pageEditor").Fill(admintest.Bag{
		"name": map[string]any{"en": "First post!", "uk": "Перший", "de": "Erster Beitrag"},
	}).Submit().AssertHasNoErrors()
	name, _ := column(t, client, "tbtop_pages", "name", "id", 11).(map[string]any)
	if name["en"] != "First post!" || name["uk"] != "Перший" || name["de"] != "Erster Beitrag" {
		t.Errorf("name = %v", name)
	}
}
