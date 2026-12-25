---
name: tbtop-cms-analytics
description: Wires site analytics on tbtop cms for Go (GA4, Meta Pixel and Conversions API, Google Tag Manager, consent banner). Use when a site needs analytics, a consent banner, server-side events, site.Track, or Config.Analytics.
---

# Site analytics on tbtop cms for Go

The editor enters the IDs under **Settings → Analytics**; the developer wires three things once and decides what is measured. Read `go doc github.com/DiVotek/tbtop-cms/go/cms AnalyticsConfig` and `go doc … Track` for the installed version first.

## 1. Wire it once

1. Root view (`resources/views/app.html`): `{{cmsAnalytics}}` first in `<head>`, before `{{vite …}}`. It writes the Consent Mode defaults, then gtag.js + the Pixel (mode "directly") or the GTM container (mode "GTM"), and `window.cmsAnalytics`. It writes nothing until the editor enters an ID.
2. Copy `assets/analytics.ts` into the site (`resources/js/analytics.ts`) and start it next to `createInertiaApp`:

   ```ts
   import { router } from "@inertiajs/react";
   import { initAnalytics } from "./analytics";

   initAnalytics(router);
   ```

   It sends a page_view on every Inertia visit after the first, fires the events the server flashed (`page.flash.cmsAnalytics`, read from Inertia's `flash` event, so a form that posts back to its own page counts too) once per `event_id`, and in GTM mode sends `file_download`. A site that copied an older `analytics.ts` copies it again.
3. A queue worker must run: server events go out from the queue (`SendAnalytics`, 5 attempts).

Done when the page source has `window.cmsAnalytics` once the editor saved a GA4 or Pixel ID, and a test lead shows in GA4 DebugView / Meta Test events (Settings → Analytics → Test event code).

## 2. Consent banner

The site renders the banner; the cms gives the data. With "Ask visitors for consent" on, nothing is measured with cookies until the visitor agrees:

```tsx
import { consent } from "./analytics";

if (consent.required && !consent.state.decided) {
    const t = consent.texts(locale); // title, text, accept, reject, policy_url
    // Accept → consent.update({ analytics: true, marketing: true })
    // Reject → consent.update({ analytics: false, marketing: false })
}
```

`consent.update` writes the `cms_consent` cookie the server reads (server events go only to what the visitor agreed to), updates Consent Mode and the Pixel, and pushes `cms_consent_update` to the dataLayer. When the visitor agrees to marketing it also sends the cms the address and referrer of the page they came to (`POST /_cms/sources`), held in memory until then, so a first visit from an ad keeps its source. Offer a "cookie settings" link that shows the banner again.

Taking a category back also removes its tags' cookies (`_ga*`, `_fbp`, `_fbc`); the server drops `cms_sources` on the next request.

On the server, `cms.ConsentOf(r).Allows(cms.ConsentMarketing)` (or `cms.ConsentAnalytics`) is the one check for anything that tracks the visitor: the banner's choice when the site asks, everything when it does not, nothing before the visitor chooses. Check it before a host's own tracking cookie or record; never parse `cms_consent` yourself.

The cms keeps traffic sources (UTM tags, gclid/fbclid…, referrer, landing path) only with marketing consent and stores them with each form submission. For a host's own record: `sources.Keep(r, "booking", id)` (package `github.com/DiVotek/tbtop-cms/go/sources`) and `cms.SourcesView("booking", "booking")` on its admin page.

## 3. Events

- The cms sends `generate_lead` from the server when a form submission is stored (event_id `lead-{id}`, params `form_id`, `form_name`, `page_id`, `submission_id`).
- A host's own server event: `site.Track(r, cms.AnalyticsEvent{Name: "sign_up", Params: …, User: cms.AnalyticsUser{Email: …}})`. Pass the request as ctx: the visitor (GA client and session, `_fbp`/`_fbc`, IP, user agent, consent) is read from it, and the next page fires the event in the browser with the same id.
- A server event without a request (a payment webhook, a job): store `cms.VisitorOf(r)` with the cart or order when the visitor is there, and pass it as `Visitor`; give a stable `ID` (the order id) when the browser fires the same event too.
- Browser-only events (view_item, add_to_cart from an API response): `track(name, params)` from `analytics.ts`; search results: `trackSearch(term, total)`, with the number of results found (`results: 0` marks a search that found nothing; register `results` as a custom metric in GA4 to see those).
- Names and params follow GA4's recommended events; Meta gets its own names (Lead, Purchase, AddToCart…). `event`, `event_id` and `cms_server` are the helper's own dataLayer fields: a param with one of these names is dropped in GTM mode.

## 4. Never counted twice

- Mode "directly": the cms puts GA4 and the Pixel; mode "GTM": only the container, and the marketer adds tags there. Never both.
- Meta dedupes the browser and the server by `event_id`; GA4 does not, so the browser skips GA4 for an event whose `server` lists `ga4`. In GTM, add `cms_server` (dataLayer variable) does not contain `ga4` to the GA4 event tag's trigger.
- With a server-side GTM URL the server sends only there (its GA4 Measurement Protocol client at `/mp/collect`); the Meta tag there reads `event_id`, `x-fb-ck-fbp`, `x-fb-ck-fbc`, `ip_override`, `user_agent`.

## 5. The developer's switches

`cms.Config.Analytics`: `Off` (no settings page, no tags, Track drops all), `Skip: []string{"generate_lead"}`, `Edit: func(ctx, e *cms.AnalyticsEvent) bool` to add params, drop user data, or drop the event (false), `PrivateParams: []string{"token"}` for a page opened by a secret in its address: Google and Meta get the address without it. In GTM mode have the marketer's tags read `page_location` from the dataLayer, not the built-in Page URL, which still holds it.
