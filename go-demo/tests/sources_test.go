package tests

import (
	"net/url"
	"strings"
	"testing"

	"github.com/DiVotek/tbtop/packages/go/admin/admintest"
	laravel "go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/laraveltest"
	"go.laravel.com/web"
	"go.laravel.com/webtest"

	"demo/bootstrap"

	"github.com/DiVotek/tbtop-cms/go/cms"
	"github.com/DiVotek/tbtop-cms/go/sources"
)

/* Traffic sources: a visitor who comes from a newsletter link and sends the
callback form leaves the link's UTM tags on the submission, unless the site
asks for consent and the visitor did not agree to marketing. */

// arrive opens the blog post from a link with UTM tags, as a browser does.
func arrive(client *laraveltest.Client) *webtest.Response {
	return client.WithHeader("Accept", "text/html").WithHeader("Referer", "https://mail.google.com/").
		Get("/blog/first-post?utm_source=newsletter&utm_medium=email&utm_campaign=spring")
}

func TestASubmissionKeepsWhereTheVisitorCameFrom(t *testing.T) {
	client := analyticsClient(t, nil, nil)
	arrive(client).AssertOK().AssertCookiePresent(sources.Cookie)
	post(client, "cb1", url.Values{"phone": {"1"}})

	client.AssertDatabaseCount(sources.Table, 1)
	panel := admintest.New(t, client.ActingAs(adminUser(t, client, "admin@example.com")).Client, "/admin")
	body := panel.Page("cms/submissions/{submission}", admintest.Params{"submission": 1}).AssertOK().Response().Body
	for _, want := range []string{"Where they came from", "newsletter · source: newsletter · medium: email · campaign: spring · /blog/first-post"} {
		if !strings.Contains(body, want) {
			t.Errorf("the submission page lacks %q", want)
		}
	}
}

// With consent asked, a visitor keeps no sources until they agree to
// marketing, and loses them when they take it back.
func TestSourcesWaitForMarketingConsent(t *testing.T) {
	client := analyticsClient(t, admintest.Bag{"consent": true}, nil)
	arrive(client).AssertOK().AssertCookieMissing(sources.Cookie)
	arrive(client.WithCookie(cms.ConsentCookie, "analytics")).AssertCookieMissing(sources.Cookie)
	post(client, "cb1", url.Values{"phone": {"1"}})
	client.AssertDatabaseEmpty(sources.Table)

	arrive(client.WithCookie(cms.ConsentCookie, "analytics.marketing")).AssertCookiePresent(sources.Cookie)
	client.WithCookie(cms.ConsentCookie, "analytics").Get("/blog/first-post").AssertCookieExpired(sources.Cookie)
	post(client.WithCookie(cms.ConsentCookie, "analytics"), "cb1", url.Values{"phone": {"2"}})
	client.AssertDatabaseEmpty(sources.Table)
}

// A visitor who agrees on the page an ad led to keeps that arrival: the page
// sends what it held in memory. Before that nothing is stored, and a click on
// the site itself is no direct visit.
func TestAnArrivalIsKeptOnceTheVisitorAgrees(t *testing.T) {
	client := analyticsClient(t, admintest.Bag{"consent": true}, nil)
	arrive(client).AssertOK().AssertCookieMissing(sources.Cookie)
	record := func(c *laraveltest.Client, url, referrer string) *webtest.Response {
		return c.PostJSON("/_cms/sources", map[string]any{"url": url, "referrer": referrer}).AssertStatus(204)
	}
	const ad = "http://localhost/blog/first-post?utm_source=newsletter&utm_medium=email"
	record(client, ad, "").AssertCookieMissing(sources.Cookie)
	record(client.WithCookie(cms.ConsentCookie, "analytics"), ad, "").AssertCookieMissing(sources.Cookie)

	agreed := client.WithCookie(cms.ConsentCookie, "analytics.marketing")
	agreed.WithHeader("Accept", "text/html").WithHeader("Referer", "http://localhost/blog").Get("/blog/first-post").AssertCookieMissing(sources.Cookie)
	record(agreed, "http://localhost/admin/profile", "").AssertCookieMissing(sources.Cookie)
	record(agreed, "http://localhost/blog", "http://localhost/").AssertCookieMissing(sources.Cookie)
	record(agreed, ad, "https://mail.google.com/").AssertCookiePresent(sources.Cookie)
	post(agreed, "cb1", url.Values{"phone": {"1"}})
	got := asJSON(column(t, client, sources.Table, "arrivals", "kind", "submission"))
	for _, want := range []string{"newsletter", "mail.google.com", "/blog/first-post"} {
		if !strings.Contains(got, want) {
			t.Errorf("the submission's arrivals lack %q: %s", want, got)
		}
	}
}

// A site that wants no sources cookie removes the middleware, and the other
// function middleware of its stacks stays.
func TestAHostTakesTheSourcesOut(t *testing.T) {
	o := bootstrap.OptionsWith(nil, nil)
	demo := o.Middleware
	o.Middleware = func(m *laravel.Middleware, cfg *config.Config) {
		demo(m, cfg)
		m.Web.Append(web.MiddlewareFunc(func(r *web.Request, next web.Next) *web.Response {
			return next(r).WithHeader("X-Host", "kept")
		}))
		m.Remove(sources.Track(nil, nil))
	}
	client := newTestClient(t, o, testEnv(t), laraveltest.RefreshDatabase)
	seedScenario(t, client, "blog")
	res := arrive(client).AssertOK().AssertCookieMissing(sources.Cookie)
	client.PostJSON("/_cms/sources", map[string]any{"url": "http://localhost/?utm_source=x"}).AssertStatus(204).AssertCookieMissing(sources.Cookie)
	if res.Header.Get("X-Host") != "kept" {
		t.Error("the host's own middleware went with it")
	}
}
