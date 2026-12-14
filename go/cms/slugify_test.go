package cms

import (
	"encoding/json"
	"os"
	"testing"
)

// Slugify matches PHP Str::slug(text, '-', language) on the samples
// go/bin/gen-ascii-languages.php recorded from PHP (testdata/slugify.json):
// uk, ru, kk, bg, de, el, tr, pl, en, a locale with a region, an unknown
// language and none.
func TestSlugifyIsPHPStrSlug(t *testing.T) {
	raw, err := os.ReadFile("testdata/slugify.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases []struct{ Text, Language, Slug string }
	if err := json.Unmarshal(raw, &cases); err != nil {
		t.Fatal(err)
	}
	for _, c := range cases {
		if got := Slugify(c.Text, c.Language); got != c.Slug {
			t.Errorf("Slugify(%q, %q) = %q, PHP %q", c.Text, c.Language, got, c.Slug)
		}
	}
}
