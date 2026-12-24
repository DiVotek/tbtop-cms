package tests

import (
	"strings"
	"testing"

	"go.laravel.com/laraveltest"

	"demo/bootstrap"

	"github.com/DiVotek/tbtop-cms/go/cms"
)

// cms:features tells a site's switches as they are: a setting's default until
// one is saved, a Config field that takes a feature away as off.
func TestFeaturesCommandShowsWhatTheSiteHasOff(t *testing.T) {
	client := newClient(t)
	client.Command("cms:features").AssertSuccessful().
		AssertOutputContains("[on] Indexing switch and robots.txt").
		AssertOutputContains("[on] 404 log").
		AssertOutputContains("[on] Backups").
		AssertOutputContains("[on] Revisions").
		AssertOutputContains("[off] Identity").
		AssertOutputContains("[off] Google Analytics 4").
		AssertOutputContains("[off] IndexNow").
		AssertOutputContains("seo.indexnow.enabled in the admin, SEO settings").
		AssertOutputContains("Config.Webhooks in the code")

	site := cms.From(client.Context())
	for group, values := range map[string]map[string]any{
		"seo":      {"seo_indexnow_enabled": true, "seo_indexing_enabled": false},
		"identity": {"identity_type": "person", "identity_legal_name": "Ada"},
	} {
		if _, err := site.SaveSettings(client.Context(), group, values); err != nil {
			t.Fatal(err)
		}
	}
	off := client.Command("cms:features --off").AssertSuccessful().
		AssertOutputContains("[off] Indexing switch and robots.txt")
	for _, on := range []string{"[on]", "IndexNow", "] Identity"} {
		if strings.Contains(off.Stdout, on) {
			t.Errorf("--off shows %q:\n%s", on, off.Stdout)
		}
	}
}

// Without the analytics there is no settings page to turn its parts on at.
func TestFeaturesCommandLeavesOutSettingsTheSiteHasNoPageFor(t *testing.T) {
	client := newTestClient(t, bootstrap.OptionsWith(func(c *cms.Config) { c.Analytics.Off, c.Revisions.Off = true, true }, nil), testEnv(t), laraveltest.RefreshDatabase)
	res := client.Command("cms:features").AssertSuccessful().
		AssertOutputContains("[off] Site analytics").
		AssertOutputContains("[off] Revisions")
	if strings.Contains(res.Stdout, "Google Analytics 4") {
		t.Errorf("the analytics parts are shown:\n%s", res.Stdout)
	}
}
