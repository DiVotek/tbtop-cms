package tests

import (
	"maps"
	"strings"
	"testing"

	"github.com/DiVotek/tbtop/packages/go/admin"
	"go.laravel.com/db"
	"go.laravel.com/laraveltest"

	"github.com/DiVotek/tbtop-cms/go/cms"

	"demo/bootstrap"
)

// pageCard reads the rendered page's own texts and pages a list of its own
// (three pages of items, not pages).
type pageCard struct{}

func (pageCard) Kind() string               { return "PageCard" }
func (pageCard) Form(*admin.S) []admin.Node { return nil }
func (pageCard) Resolve(rc *cms.ResolveContext, _ cms.Input) (map[string]any, error) {
	heading, hasHeading := rc.PageText("heading")
	name, _ := rc.PageText("name")
	page := rc.RequestedPage()
	rc.Paginate(page, 3)
	if rc.Query("filter") != "" {
		rc.NoIndex()
	}

	return map[string]any{"heading": heading, "hasHeading": hasHeading, "name": name, "body": rc.PageBodyHTML(), "page": page}, nil
}

func pageCardClient(t *testing.T) *laraveltest.Client {
	t.Helper()
	client := newTestClient(t,
		bootstrap.OptionsWith(func(c *cms.Config) { c.Blocks = append(c.Blocks, pageCard{}) }, nil),
		testEnv(t),
		laraveltest.RefreshDatabase,
	)
	seedScenario(t, client, "landing")
	exec(t, client, func() error {
		_, err := db.Table("tbtop_pages").WhereEq("id", 1).Update(client.Context(), db.Values{
			"content": `[{"id":"card","kind":"PageCard","active":true,"data":{}}]`,
			"heading": `{"en":"Who we are"}`,
			"body":    `{"en":{"root":{"type":"root","children":[{"type":"paragraph","children":[{"type":"text","text":"Since 1999."}]}]}}}`,
		})

		return err
	})
	staleContent(t, client)

	return client
}

func pageCardProps(t *testing.T, client *laraveltest.Client, uri string) map[string]any {
	t.Helper()
	render := inertiaProps(t, client, uri)["render"].(map[string]any)
	block, ok := render["elements"].(map[string]any)["card"].(map[string]any)
	if !ok {
		t.Fatalf("%s renders no PageCard: %v", uri, render)
	}

	return block["props"].(map[string]any)
}

// A block reads the page's heading, name and Body in the page's locale,
// falling back to the default locale.
func TestABlockReadsThePageTextsWithTheDefaultLocaleFallback(t *testing.T) {
	client := pageCardClient(t)

	en := pageCardProps(t, client, "/about-us")
	if en["heading"] != "Who we are" || en["hasHeading"] != true || en["name"] != "About us" || en["body"] != "<p>Since 1999.</p>" {
		t.Fatalf("en = %v", en)
	}
	uk := pageCardProps(t, client, "/uk/pro-nas")
	if uk["heading"] != "Who we are" || uk["name"] != "Про нас" || uk["body"] != "<p>Since 1999.</p>" {
		t.Fatalf("uk = %v, want the en heading and body as fallback", uk)
	}
}

// A block that pages its own list gives page 2 its own canonical, and a page
// past the last a 404, as a paged archive of pages does.
func TestABlockPagingItsOwnListMovesTheCanonicalAndAnswers404PastTheEnd(t *testing.T) {
	client := pageCardClient(t)

	if page := pageCardProps(t, client, "/about-us?page=2")["page"]; page != float64(2) {
		t.Fatalf("page = %v, want 2", page)
	}
	seo := inertiaProps(t, client, "/about-us?page=2")["seo"].(map[string]any)
	if seo["canonical"] != "http://localhost/about-us?page=2" {
		t.Fatalf("canonical = %v", seo["canonical"])
	}
	client.WithHeader("X-Inertia", "true").Get("/about-us?page=4").AssertStatus(404)
}

// Page 2 of an archive names no other language as its translation, in the head
// or the markdown twin, while the seo prop keeps the languages' first pages
// for a language switcher. A language the page is not translated into is in
// neither.
func TestPageTwoHasNoHreflangButKeepsTheLanguageLinks(t *testing.T) {
	client := pageCardClient(t)
	en := map[string]any{"locale": "en", "url": "http://localhost/about-us"}
	uk := map[string]any{"locale": "uk", "url": "http://localhost/uk/pro-nas"}
	check := func(uri string, paged, hreflang bool, languages ...map[string]any) {
		t.Helper()
		seo := inertiaProps(t, client, uri)["seo"].(map[string]any)
		got := map[any]any{}
		for _, raw := range seo["alternates"].([]any) {
			a := raw.(map[string]any)
			got[a["locale"]] = a["url"]
		}
		want := map[any]any{}
		for _, l := range languages {
			want[l["locale"]] = l["url"]
		}
		if !maps.Equal(got, want) {
			t.Errorf("%s: alternates = %v, want %v", uri, got, want)
		}
		if (seo["paged"] == true) != paged {
			t.Errorf("%s: paged = %v, want %v", uri, seo["paged"], paged)
		}
		body := client.Get(uri).AssertOK().Body
		for _, tag := range []string{"hreflang=", "x-default", "og:locale:alternate"} {
			if strings.Contains(body, tag) != hreflang {
				t.Errorf("%s: the head has %s = %v, want %v", uri, tag, !hreflang, hreflang)
			}
		}
	}

	check("/about-us", false, true, en, uk)
	check("/about-us?page=2", true, false, en, uk)
	check("/uk/pro-nas?page=2", true, false, en, uk)
	if md := client.Get("/about-us.md").AssertOK().Body; !strings.Contains(md, "alternates:") {
		t.Errorf("page 1 markdown names no alternates:\n%s", md)
	}
	if md := client.Get("/about-us.md?page=2").AssertOK().Body; strings.Contains(md, "alternates:") {
		t.Errorf("page 2 markdown names alternates:\n%s", md)
	}

	exec(t, client, func() error {
		_, err := db.Table("tbtop_page_slugs").WhereEq("page_id", 1).WhereEq("locale", "uk").Delete(client.Context())

		return err
	})
	staleContent(t, client)
	check("/about-us", false, false, en)
	check("/about-us?page=2", true, false, en)
}

// A block that filters its list by the query keeps that view out of the
// index; the canonical stays the page's.
func TestABlockFilteringByTheQueryMarksThePageNoindex(t *testing.T) {
	client := pageCardClient(t)

	if seo := inertiaProps(t, client, "/about-us")["seo"].(map[string]any); seo["noindex"] == true {
		t.Fatalf("plain page noindex: %v", seo)
	}
	seo := inertiaProps(t, client, "/about-us?filter=red")["seo"].(map[string]any)
	if seo["noindex"] != true || seo["canonical"] != "http://localhost/about-us" {
		t.Fatalf("filtered seo = noindex %v, canonical %v", seo["noindex"], seo["canonical"])
	}
}
