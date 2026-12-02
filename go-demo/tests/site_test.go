package tests

import (
	"strings"
	"testing"
	"time"
)

// A first visit gets the page's SEO in the server-rendered <head>: title,
// canonical, hreflang alternates and JSON-LD, with no SSR.
func TestAFirstVisitRendersTheSeoHead(t *testing.T) {
	var input goldenInput
	readJSON(t, fixtures+"/blog/input.json", &input)
	now, _ := time.Parse(time.RFC3339, input.Now)
	client := newClient(t)
	client.TravelTo(now)
	seed(t, client, input)

	body := client.Get("/blog/first-post").AssertOK().Body
	for _, want := range []string{
		"<title data-inertia=\"title\">Our first post</title>",
		`rel="canonical" href="http://localhost/blog/first-post"`,
		`href="http://localhost/uk/blog/persii-dopis" hreflang="uk"`,
		`application/ld+json`,
		`"@type":"BreadcrumbList"`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("the page head lacks %s", want)
		}
	}
}
