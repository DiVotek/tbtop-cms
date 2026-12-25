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

// {date} in a title template is a live page's publication date as the page's
// language writes it; a language the cms has no words for gets digits.
func TestTheTitleTemplateHasThePublicationDate(t *testing.T) {
	client, _ := blogAdmin(t)
	exec(t, client, func() error {
		if err := db.Table("tbtop_languages").Insert(client.Context(), db.Values{"locale": "de", "name": "Deutsch", "is_frontend_active": true, "is_default": false, "sort_order": 3}); err != nil {
			return err
		}
		if err := db.Table("tbtop_page_slugs").Insert(client.Context(), db.Values{"page_id": 11, "locale": "de", "slug": "first-post", "path": "blog/first-post"}); err != nil {
			return err
		}
		_, err := db.Table("tbtop_pages").WhereIn("id", []any{11, 13}).Update(client.Context(), db.Values{"published_at": "2025-12-05 10:00:00"})

		return err
	})
	setSetting(t, client, "seo.title_template", `{"en":"{title} {sep} {date}","uk":"{title} {sep} {date}","de":"{title} {sep} {date}"}`)
	staleContent(t, client)
	for path, want := range map[string]string{
		"/blog/first-post": "Our first post — December 5, 2025", "/uk/bloh/pershyy-dopys": "Перший допис — 5 грудня 2025 р.",
		"/de/blog/first-post": "First post — 2025-12-05", "/blog/draft-post": "Draft post",
	} {
		if got := inertiaProps(t, client, path)["seo"].(map[string]any)["title"]; got != want {
			t.Errorf("%s: title %q, want %q", path, got, want)
		}
	}
}
