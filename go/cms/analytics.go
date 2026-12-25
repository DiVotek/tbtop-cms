package cms

import (
	"context"
	"encoding/json"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"go.laravel.com/inertia"
	"go.laravel.com/queue"
	"go.laravel.com/str"
	"go.laravel.com/web"
)

/* Site analytics. The editor enters the IDs under Settings → Analytics and the
site measures: the cms writes the tags into the root view ({{cmsAnalytics}}),
and the events it or the host tracks on the server go out from the queue to
GA4 (Measurement Protocol) and Meta (Conversions API), or to a server-side
GTM. An event tracked during a request is also flashed to the next page
(page.flash.cmsAnalytics), so the browser fires it with the same event_id:
Meta drops the twin, and the browser skips GA4 for an event the server
already sent there (GA4 does not dedupe). */

// AnalyticsConfig is what the developer decides about the site's analytics;
// the IDs are the editor's, under Settings → Analytics.
type AnalyticsConfig struct {
	// Off turns analytics off: no Analytics settings page, no tags in the
	// root view, Track drops every event.
	Off bool
	// Skip are event names (generate_lead, purchase…) Track drops.
	Skip []string
	// Edit sees every event before it goes out, and may change it (add a
	// param, drop the email); false drops it.
	Edit func(ctx context.Context, e *AnalyticsEvent) bool
	// PrivateParams are query parameters whose value nobody else may see (the
	// token of a "your booking" link): the page address and the referrer reach
	// Google and Meta without them. A package appends its own.
	PrivateParams []string
}

// AnalyticsEvent is one measured event, named and shaped as GA4 recommends
// (generate_lead, purchase with transaction_id, value, currency, items).
// Meta takes the same event under its own name (Lead, Purchase…).
type AnalyticsEvent struct {
	// Name is the GA4 event name: [a-zA-Z][a-zA-Z0-9_]*, at most 40 characters.
	Name string `json:"name"`
	// ID is the event_id the browser and the server share; "" takes a fresh
	// one. Give a stable one (the order id) where the browser fires it too.
	ID string `json:"id"`
	// Params are the GA4 params: value, currency, items, transaction_id,
	// search_term, form_id…
	Params map[string]any `json:"params,omitempty"`
	// User is who did it, for the platforms' matching: sent hashed (SHA-256).
	User AnalyticsUser `json:"user"`
	// Visitor is the browser it happened in: Track reads it from the
	// request when ctx is one and Visitor is empty. A queued job or a
	// payment webhook gives the one stored with the cart or the order.
	Visitor Visitor `json:"visitor"`
	// Time is when it happened; zero is now.
	Time time.Time `json:"time"`
}

// AnalyticsUser is who an event is about. Each value is normalized and
// hashed (SHA-256) before it leaves the server.
type AnalyticsUser struct {
	Email      string `json:"email,omitempty"`
	Phone      string `json:"phone,omitempty"`
	ExternalID string `json:"externalId,omitempty"`
}

// BrowserEvent is an event as the site's frontend gets it: the cms flashes
// the ones tracked during a request as page.flash.cmsAnalytics. Server names
// where the server already sent it ("ga4", "meta", "sgtm"): the frontend
// still fires it there with EventID (Meta dedupes), except GA4.
type BrowserEvent struct {
	Event   string         `json:"event"`
	EventID string         `json:"event_id"`
	Params  map[string]any `json:"params,omitempty"`
	Server  []string       `json:"server"`
}

// AnalyticsFlash is the Inertia flash key of the events tracked during a
// request.
const AnalyticsFlash = "cmsAnalytics"

// inertiaFlash is the session key where Inertia keeps the flash no page has
// shown yet: key to JSON. The page that shows it removes it. The inertia
// package writes it (inertia.Flash) but has no reader.
const inertiaFlash = "inertia.flash_data"

// Track measures the event e, such as a lead or a purchase. Config.Analytics.Skip and Edit see it, then the server
// sends it where the editor's settings and the visitor's consent allow (from
// the queue, with retries), and, when ctx is a page request, the next page
// gets it as a BrowserEvent. Off, or with nothing set up, it does nothing.
//
//	err := site.Track(r, cms.AnalyticsEvent{Name: "sign_up", Params: map[string]any{"method": "email"}})
func (c *CMS) Track(ctx context.Context, e AnalyticsEvent) error {
	a := c.cfg.Analytics
	if a.Off || e.Name == "" || slices.Contains(a.Skip, e.Name) {
		return nil
	}
	r, _ := ctx.(*web.Request)
	if e.Visitor.empty() && r != nil {
		e.Visitor = VisitorOf(r)
	}
	if e.ID == "" {
		e.ID = strings.ToLower(str.ULID())
	}
	if e.Time.IsZero() {
		e.Time = time.Now().UTC()
	}
	e.Params = maps.Clone(e.Params)
	e.Visitor.PageURL = a.withoutPrivateParams(e.Visitor.PageURL)
	if a.Edit != nil && !a.Edit(ctx, &e) {
		return nil
	}
	set, err := c.analyticsSettings(ctx)
	if err != nil {
		return err
	}
	if !set.measures() {
		return nil
	}
	consent := set.consentOf(e.Visitor)
	targets := set.serverTargets(consent)
	for _, target := range targets {
		if _, err := queue.Dispatch(ctx, SendAnalytics{Event: e, Target: target}); err != nil {
			return err
		}
	}
	if r != nil {
		flashBrowserEvent(r, BrowserEvent{Event: e.Name, EventID: e.ID, Params: e.Params, Server: nonNil(targets)})
	}

	return nil
}

// Track is From(ctx).Track.
func Track(ctx context.Context, e AnalyticsEvent) error { return From(ctx).Track(ctx, e) }

func nonNil(list []string) []string {
	if list == nil {
		return []string{}
	}

	return list
}

// flashBrowserEvent hands e to the next page; a JSON call (not Inertia) has no
// next page, and a request without a session nowhere to keep it. It adds e to
// the events no page has shown yet (this request's, or those of the redirects
// before it): inertia.Flash replaces what its key holds.
func flashBrowserEvent(r *web.Request, e BrowserEvent) {
	if wantsJSON(r) || !hasSession(r) {
		return
	}
	waiting, _ := r.Session().Value[map[string]string](inertiaFlash)
	var events []any
	if list := waiting[AnalyticsFlash]; list != "" {
		var earlier []json.RawMessage
		if err := json.Unmarshal([]byte(list), &earlier); err == nil {
			for _, raw := range earlier {
				events = append(events, raw)
			}
		}
	}
	inertia.Flash(r, AnalyticsFlash, append(events, e))
}

func wantsJSON(r *web.Request) bool {
	return r.Header.Get("X-Inertia") == "" && strings.Contains(r.Header.Get("Accept"), "json")
}

func hasSession(r *web.Request) (ok bool) {
	defer func() {
		if recover() != nil {
			ok = false
		}
	}()
	_ = r.Session()

	return true
}

// trackLead is the server's generate_lead for a stored submission.
func (c *CMS) trackLead(r *web.Request, sc *SubmitContext) {
	params := map[string]any{"form_id": sc.blockID, "form_name": sc.kind, "page_id": sc.Page.ID, "submission_id": sc.savedID}
	if err := c.Track(r, AnalyticsEvent{Name: "generate_lead", ID: "lead-" + strconv.FormatInt(sc.savedID, 10), Params: params}); err != nil {
		report(r, err, "tracking generate_lead")
	}
}
