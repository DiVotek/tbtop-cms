package tests

import (
	"strings"
	"testing"

	"github.com/DiVotek/tbtop/packages/go/admin/admintest"

	demolang "demo/lang"
	cmslang "github.com/DiVotek/tbtop-cms/go/cms/lang"
)

// The FAQ block writes keys of the demo's dictionaries (demo/lang): the
// editor shows them in the admin's language, switched without a restart.
func TestHostStringsFollowTheAdminLanguage(t *testing.T) {
	_, panel := landingAdmin(t)
	edit := func() *admintest.Page {
		return panel.Page("cms/pages/{page}/edit", admintest.Params{"page": 1}).AssertOK()
	}
	edit().CallAction("addBlock_faq").AssertNotified("Block added.")

	body := edit().Response().Body
	for _, want := range []string{`"FAQ"`, `"Heading"`, `"Questions"`, `"A list of questions and answers; publishes a FAQPage schema.org node."`} {
		if !strings.Contains(body, want) {
			t.Errorf("en: the editor lacks %s", want)
		}
	}
	if strings.Contains(body, "blocks.faq.") || strings.Contains(body, "blocks.category.") {
		t.Errorf("en: the editor shows a key")
	}

	panel.Page("profile").Form("preferences").Fill(admintest.Bag{"locale": "uk", "theme": "light"}).Submit().AssertHasNoErrors()
	body = edit().Response().Body
	for _, want := range []string{`"Питання та відповіді"`, `"Заголовок"`, `"Відповідь"`, `"Довідка"`, `"Список питань і відповідей; публікує вузол schema.org FAQPage."`} {
		if !strings.Contains(body, want) {
			t.Errorf("uk: the editor lacks %s", want)
		}
	}
	if strings.Contains(body, "blocks.faq.") || strings.Contains(body, "blocks.category.") {
		t.Errorf("uk: the editor shows a key")
	}
	if strings.Contains(body, `"FAQ"`) {
		t.Errorf("uk: the editor still shows the English label")
	}
}

// What an editor types stays as typed, even when it equals a key: on the
// site and in the editor's field.
func TestContentEqualToAKeyIsNotTranslated(t *testing.T) {
	client, panel := landingAdmin(t)
	panel.Page("cms/pages/{page}/edit", admintest.Params{"page": 1}).CallAction("addBlock_faq").AssertNotified("Block added.")
	content := column(t, client, "tbtop_pages", "content", "id", 1).([]any)
	id := content[len(content)-1].(map[string]any)["id"].(string)
	edit := func() *admintest.Page { return panel.Page("cms/pages/{page}/edit", admintest.Params{"page": 1}) }
	edit().Form().Fill(admintest.Bag{"block_" + id + "_heading": map[string]any{"en": "blocks.faq.heading", "uk": "blocks.faq.heading"}, "block_" + id + "_active": true}).Submit().AssertHasNoErrors()

	if body := client.Get("/about-us").AssertOK().Body; !strings.Contains(body, `blocks.faq.heading`) || strings.Contains(body, `"Heading"`) {
		t.Errorf("the site translated the block's content")
	}
	edit().AssertFieldValue("block_"+id+"_heading", map[string]any{"en": "blocks.faq.heading", "uk": "blocks.faq.heading"})
}

// The pages list's type tabs read the admin's language, as its Type column
// does: a cms type's tab and a host type whose Label is a dictionary key.
func TestPageTabsFollowTheAdminLanguage(t *testing.T) {
	_, panel := landingAdmin(t)
	panel.Page("profile").Form("preferences").Fill(admintest.Bag{"locale": "uk", "theme": "light"}).Submit().AssertHasNoErrors()

	body := panel.Page("cms/pages").AssertOK().Response().Body
	tabs := body[strings.Index(body, `"tabs":[`):]
	tabs = tabs[:strings.Index(tabs, "]")]
	for _, want := range []string{`"label":"Лендінг","name":"type_landing"`} {
		if !strings.Contains(tabs, want) {
			t.Errorf("uk: the tabs lack %s: %s", want, tabs)
		}
	}
	if strings.Contains(tabs, "page_types.") || strings.Contains(tabs, `"label":"Landing"`) {
		t.Errorf("uk: a tab shows a key or the English label: %s", tabs)
	}
}

// A host settings group written with keys reads the admin's language: its
// page title, its nav entry and its fields.
func TestASettingsGroupFollowsTheAdminLanguage(t *testing.T) {
	_, panel := landingAdmin(t)
	body := panel.Page("cms/settings/shop").AssertOK().Response().Body
	if !strings.Contains(body, `"Shop"`) || !strings.Contains(body, `"Currency"`) || strings.Contains(body, "shop.settings.") {
		t.Errorf("en: the shop settings page shows a key or lacks its texts")
	}

	panel.Page("profile").Form("preferences").Fill(admintest.Bag{"locale": "uk", "theme": "light"}).Submit().AssertHasNoErrors()
	body = panel.Page("cms/settings/shop").AssertOK().Response().Body
	if strings.Count(body, `"Магазин"`) < 2 || !strings.Contains(body, `"Валюта"`) || strings.Contains(body, "shop.settings.") {
		t.Errorf("uk: want the title and nav entry Магазин and the field Валюта")
	}
}

// The demo's lang files word only strings the cms has: a typo in a tbtop-cms::
// key fails here, not on the site.
func TestTheDemoTranslationsNameCmsStrings(t *testing.T) {
	if err := cmslang.Check(demolang.Files); err != nil {
		t.Fatal(err)
	}
}
