package tests

import (
	"context"
	"encoding/json"
	"net/url"
	"strings"
	"testing"

	"github.com/DiVotek/tbtop/packages/go/admin/admintest"
	laravel "go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/httpclienttest"
	"go.laravel.com/inertia"
	"go.laravel.com/laraveltest"
	"go.laravel.com/routing"
	"go.laravel.com/web"

	"github.com/DiVotek/tbtop-cms/go/cms"

	"demo/bootstrap"
)

/* Site analytics: the editor's IDs under Settings → Analytics put the tags on
the site, and a form's lead goes out from the server to GA4 and Meta with the
event_id the next page hands to the browser. */

const (
	gaCookie  = "GA1.1.111.222"
	gaSession = "GS2.1.s1700000000$o1$g0$t1700000100"
)

// analyticsClient is the blog with the callback form, its analytics set up
// by the admin as values says.
func analyticsClient(t *testing.T, values admintest.Bag, change func(*cms.Config)) *laraveltest.Client {
	t.Helper()

	return analyticsClientOn(t, values, bootstrap.OptionsWith(change, nil))
}

// analyticsClientOn is analyticsClient on opts.
func analyticsClientOn(t *testing.T, values admintest.Bag, opts laravel.Options) *laraveltest.Client {
	t.Helper()
	client := newTestClient(t, opts, testEnv(t), laraveltest.RefreshDatabase)
	seedScenario(t, client, "blog")
	addBlocks(t, client, 1, map[string]any{"id": "cb1", "kind": "callback", "data": map[string]any{}})
	if values != nil {
		admin := client.ActingAs(adminUser(t, client, "admin@example.com"))
		admintest.New(t, admin.Client, "/admin").Page("cms/analytics-settings").Form("analyticsSettings").
			Fill(values).Submit().AssertHasNoErrors()
	}

	return client
}

var directKeys = admintest.Bag{
	"ga4_id": "G-ABC123", "ga4_api_secret": "ga-secret", "meta_pixel_id": "123456", "meta_capi_token": "meta-token",
}

// A lead is sent once to GA4 and once to Meta with one event_id, the
// visitor's GA client and session and Meta's cookie; the next page gets it
// with the targets the server took, so the browser skips GA4.
func TestALeadGoesToGA4AndMetaFromTheServer(t *testing.T) {
	client := analyticsClient(t, directKeys, nil)
	fake := httpclienttest.New(client).PreventStrayRequests().
		Respond("https://www.google-analytics.com/*", httpclienttest.JSON(map[string]any{})).
		Respond("https://graph.facebook.com/*", httpclienttest.JSON(map[string]any{"events_received": 1}))

	visitor := client.WithCookie("_ga", gaCookie).WithCookie("_ga_ABC123", gaSession).WithCookie("_fbp", "fb.1.17.42").
		WithHeader("User-Agent", "TestBrowser/1")
	visitor.WithoutRedirects().From("http://example.com/blog/first-post?fbclid=click1").
		Post("/_cms/forms/en/1/cb1", url.Values{"phone": {"123"}}).AssertRedirect("http://example.com/blog/first-post?fbclid=click1")

	sent := fake.Sent()
	if len(sent) != 2 {
		t.Fatalf("sent %d requests, want GA4 and Meta", len(sent))
	}
	var ga, meta *httpclienttest.Request
	for _, r := range sent {
		if strings.HasPrefix(r.URL, "https://www.google-analytics.com/mp/collect?") {
			ga = r
		} else {
			meta = r
		}
	}
	if !strings.Contains(ga.URL, "measurement_id=G-ABC123") || !strings.Contains(ga.URL, "api_secret=ga-secret") {
		t.Errorf("GA4 url = %s", ga.URL)
	}
	var gaBody struct {
		ClientID string `json:"client_id"`
		Events   []struct {
			Name   string         `json:"name"`
			Params map[string]any `json:"params"`
		} `json:"events"`
	}
	_ = json.Unmarshal(ga.Body, &gaBody)
	if gaBody.ClientID != "111.222" || len(gaBody.Events) != 1 || gaBody.Events[0].Name != "generate_lead" ||
		gaBody.Events[0].Params["session_id"] != "1700000000" || gaBody.Events[0].Params["form_id"] != "cb1" {
		t.Errorf("GA4 body = %s", ga.Body)
	}
	eventID, _ := gaBody.Events[0].Params["event_id"].(string)
	if meta.URL != "https://graph.facebook.com/v26.0/123456/events?access_token=meta-token" {
		t.Errorf("Meta url = %s", meta.URL)
	}
	var metaBody struct {
		Data []struct {
			Name     string         `json:"event_name"`
			ID       string         `json:"event_id"`
			UserData map[string]any `json:"user_data"`
		} `json:"data"`
	}
	_ = json.Unmarshal(meta.Body, &metaBody)
	if len(metaBody.Data) != 1 || metaBody.Data[0].Name != "Lead" || metaBody.Data[0].ID != eventID || eventID == "" ||
		metaBody.Data[0].UserData["fbp"] != "fb.1.17.42" || metaBody.Data[0].UserData["client_user_agent"] != "TestBrowser/1" ||
		!strings.HasSuffix(asText(metaBody.Data[0].UserData["fbc"]), ".click1") {
		t.Errorf("Meta body = %s", meta.Body)
	}

	page := client.WithHeader("X-Inertia", "true").Get("/blog/first-post")
	events := page.Flash[[]cms.BrowserEvent](cms.AnalyticsFlash)
	if len(events) != 1 || events[0].Event != "generate_lead" || events[0].EventID != eventID ||
		strings.Join(events[0].Server, ",") != "ga4,meta" {
		t.Errorf("flashed = %+v", events)
	}
}

// The browser gets each event with one page: all of a request's events
// together, one a redirect chain has not shown yet with the page at its end,
// and none again when the page that showed it, or a later one, tracks too.
func TestTheBrowserGetsEachEventOnce(t *testing.T) {
	opts := bootstrap.OptionsWith(nil, nil)
	hostWeb := opts.Routes.Web
	opts.Routes.Web = func(route *routing.Router, cfg *config.Config) {
		hostWeb(route, cfg)
		// Tracks each of ?track, then goes ?to or shows a page.
		route.Get("/track", func(r *web.Request) *web.Response {
			for _, name := range r.URL.Query()["track"] {
				if err := cms.Track(r, cms.AnalyticsEvent{Name: name, ID: name}); err != nil {
					return web.Fail(err)
				}
			}
			if to := r.URL.Query().Get("to"); to != "" {
				return web.Redirect(to)
			}

			return inertia.Render("Tracked", nil)
		})
	}
	client := analyticsClientOn(t, admintest.Bag{"ga4_id": "G-ABC123"}, opts).
		WithoutRedirects().WithHeader("X-Inertia", "true")

	for _, step := range []struct{ url, want string }{
		{"/track?track=a&track=b", "a,b"},
		{"/track?track=c", "c"},
		{"/track?track=d&to=/track", ""},
		{"/track?track=e&to=/track", ""},
		{"/track?track=f", "d,e,f"},
		{"/track?track=g", "g"},
		{"/track", ""},
	} {
		res := client.Get(step.url)
		res.AssertSessionMissing("_cms_analytics")
		if step.want == "" {
			if res.Status == 200 {
				res.AssertFlashMissing(cms.AnalyticsFlash)
			}

			continue
		}
		var got []string
		for _, e := range res.Flash[[]cms.BrowserEvent](cms.AnalyticsFlash) {
			got = append(got, e.EventID)
		}
		if strings.Join(got, ",") != step.want {
			t.Errorf("%s flashed %v, want %q", step.url, got, step.want)
		}
	}
}

// A site that asks for consent sends nothing until the visitor agrees, and
// then only to what they agreed to.
func TestConsentDecidesWhereALeadGoes(t *testing.T) {
	keys := admintest.Bag{"consent": true}
	for k, v := range directKeys {
		keys[k] = v
	}
	client := analyticsClient(t, keys, nil)
	fake := httpclienttest.New(client).PreventStrayRequests().
		Respond("https://www.google-analytics.com/*", httpclienttest.JSON(map[string]any{}))

	post(client, "cb1", url.Values{"phone": {"1"}})
	fake.AssertNothingSent()

	post(client.WithCookie(cms.ConsentCookie, "analytics"), "cb1", url.Values{"phone": {"2"}})
	if sent := fake.Sent(); len(sent) != 1 || !strings.HasPrefix(sent[0].URL, "https://www.google-analytics.com/") {
		t.Errorf("sent = %d, want GA4 only", len(sent))
	}
}

// With a server-side GTM the server sends to it alone; the root view has
// only the GTM container.
func TestGTMModeSendsToTheServerContainerOnly(t *testing.T) {
	keys := admintest.Bag{"mode": "gtm", "gtm_id": "GTM-XYZ", "sgtm_url": "https://sgtm.example.com"}
	for k, v := range directKeys {
		keys[k] = v
	}
	client := analyticsClient(t, keys, nil)
	fake := httpclienttest.New(client).PreventStrayRequests().
		Respond("https://sgtm.example.com/*", httpclienttest.JSON(map[string]any{}))

	post(client.WithCookie("_fbp", "fb.1.1.9"), "cb1", url.Values{"phone": {"1"}})
	sent := fake.Sent()
	if len(sent) != 1 || !strings.HasPrefix(sent[0].URL, "https://sgtm.example.com/mp/collect?measurement_id=G-ABC123") ||
		!strings.Contains(string(sent[0].Body), `"x-fb-ck-fbp":"fb.1.1.9"`) {
		t.Fatalf("sent = %+v", sent)
	}

	body := client.Get("/blog/first-post").AssertOK().Body
	if !strings.Contains(body, "gtm.js?id=") || !strings.Contains(body, `"GTM-XYZ"`) || strings.Contains(body, "gtag/js") || strings.Contains(body, "fbevents.js") {
		t.Errorf("head = %s", head(body))
	}
}

// Direct mode puts consent defaults, gtag.js and the Pixel in the root view.
func TestDirectModeTagsTheSite(t *testing.T) {
	client := analyticsClient(t, admintest.Bag{"ga4_id": "G-ABC123", "meta_pixel_id": "123456", "consent": true,
		"consent_title": map[string]any{"en": "Cookies?"}}, nil)
	body := client.Get("/blog/first-post").AssertOK().Body
	h := head(body)
	for _, want := range []string{`gtag("consent","default"`, "gtag/js?id=G-ABC123", `gtag("config","G-ABC123")`, `fbq("init","123456")`, `"required":true`, `"Cookies?"`} {
		if !strings.Contains(h, want) {
			t.Errorf("head lacks %s", want)
		}
	}
	if strings.Index(h, `gtag("consent","default"`) > strings.Index(h, "gtag/js") {
		t.Error("consent defaults must come before gtag.js")
	}
	if strings.Contains(h, "ga-secret") {
		t.Error("a secret reached the page")
	}
}

// A private query parameter reaches no platform: the server's events name the
// page without it, and the browser's guard runs before the tags.
func TestPrivateParamsStayOnTheSite(t *testing.T) {
	client := analyticsClient(t, directKeys, func(c *cms.Config) { c.Analytics.PrivateParams = []string{"token"} })
	h := head(client.Get("/blog/first-post?token=SECRET").AssertOK().Body)
	guard := strings.Index(h, "a.private.map")
	if guard < 0 || guard > strings.Index(h, "gtag/js") || !strings.Contains(h, `"private":["token"]`) || !strings.Contains(h, "holdPixel();") {
		t.Error("the head lacks the guard before the tags")
	}
	fake := httpclienttest.New(client).PreventStrayRequests().
		Respond("https://www.google-analytics.com/*", httpclienttest.JSON(map[string]any{})).
		Respond("https://graph.facebook.com/*", httpclienttest.JSON(map[string]any{}))
	client.WithoutRedirects().From("http://example.com/blog?token=SECRET&page=2").Post("/_cms/forms/en/1/cb1", url.Values{"phone": {"1"}})
	if len(fake.Sent()) != 2 {
		t.Fatalf("sent %d, want GA4 and Meta", len(fake.Sent()))
	}
	for _, r := range fake.Sent() {
		if !strings.Contains(string(r.Body), `"http://example.com/blog?page=2"`) {
			t.Errorf("%s does not name the page without its token: %s", r.URL, r.Body)
		}
	}
}

// Config.Analytics: Off removes the page, the tags and the sends; Skip drops
// an event; Edit changes one or drops it.
func TestTheDeveloperSwitchesAnalytics(t *testing.T) {
	off := analyticsClient(t, nil, func(c *cms.Config) { c.Analytics.Off = true })
	admin := off.ActingAs(adminUser(t, off, "admin@example.com"))
	admintest.New(t, admin.Client, "/admin").Page("cms/analytics-settings").AssertStatus(404)

	skipped := analyticsClient(t, directKeys, func(c *cms.Config) { c.Analytics.Skip = []string{"generate_lead"} })
	fake := httpclienttest.New(skipped).PreventStrayRequests()
	post(skipped, "cb1", url.Values{"phone": {"1"}})
	fake.AssertNothingSent()

	edited := analyticsClient(t, directKeys, func(c *cms.Config) {
		c.Analytics.Edit = func(_ context.Context, e *cms.AnalyticsEvent) bool {
			e.Params["lead_source"] = "site"

			return e.Name != "generate_lead" || e.Params["form_id"] == "cb1"
		}
	})
	fake = httpclienttest.New(edited).PreventStrayRequests().
		Respond("https://www.google-analytics.com/*", httpclienttest.JSON(map[string]any{})).
		Respond("https://graph.facebook.com/*", httpclienttest.JSON(map[string]any{}))
	post(edited, "cb1", url.Values{"phone": {"1"}})
	if len(fake.Sent()) != 2 {
		t.Fatalf("sent %d, want GA4 and Meta", len(fake.Sent()))
	}
	for _, r := range fake.Sent() {
		if !strings.Contains(string(r.Body), `"lead_source":"site"`) {
			t.Errorf("%s lacks the edited param: %s", r.URL, r.Body)
		}
	}
}

// head is the document up to </head>.
func head(body string) string {
	h, _, _ := strings.Cut(body, "</head>")

	return h
}
