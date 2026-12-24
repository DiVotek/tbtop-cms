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
	if res.Header.Get("X-Host") != "kept" {
		t.Error("the host's own middleware went with it")
	}
}
