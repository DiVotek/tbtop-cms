package tests

import (
	"strings"
	"testing"

	"go.laravel.com/db"
)

// The SEO tab carries the search and social cards and the checklist, as the
// cms admin bundle renders them, with placeholders of what a blank field
// resolves to.
func TestTheSeoTabPreviewsAndChecksThePage(t *testing.T) {
	client, panel := blogAdmin(t)
	if _, err := db.Table("tbtop_pages").WhereEq("id", 12).Update(client.Context(), db.Values{
		"seo": `{"title":{"en":"Our first post"},"focus_keyword":{"en":"first"}}`,
	}); err != nil {
		t.Fatal(err)
	}
	body := pageEditor(panel, 12).Response().Body
	for _, want := range []string{
		`"cms:serpPreview"`, `"cms:ogPreview"`, `"cms:seoChecklist"`,
		`"key":"duplicate_title","label":"Unique title","required":true,"status":"warn"`,
		`"key":"focus_keyword_in_title","label":"Keyword in title","required":false,"status":"pass"`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("the SEO tab lacks %s", want)
		}
	}
	if !strings.Contains(body, `"placeholder":{"en":"Our first post`) {
		t.Errorf("the SEO title has no computed placeholder: %s", truncate(body))
	}
}

// A canonical override is the page's canonical, as PHP; one that is no
// absolute http(s) URL is ignored.
func TestACanonicalOverrideReachesTheHead(t *testing.T) {
	client := blogClient(t)
	set := func(canonical string) {
		if _, err := db.Table("tbtop_pages").WhereEq("id", 11).Update(client.Context(), db.Values{
			"seo": `{"canonical":{"en":"` + canonical + `"}}`,
		}); err != nil {
			t.Fatal(err)
		}
	}
	set("https://elsewhere.example/post")
	if body := client.Get("/blog/first-post").AssertOK().Body; !strings.Contains(body, `rel="canonical" href="https://elsewhere.example/post"`) {
		t.Errorf("the override is not the canonical")
	}
	set("javascript:alert(1)")
	if body := client.Get("/blog/first-post").AssertOK().Body; !strings.Contains(body, `rel="canonical" href="http://localhost/blog/first-post"`) {
		t.Errorf("an unsafe override must be ignored")
	}
}
