<!-- Written by TestFeatures from go/internal/features and the code; do not edit. -->

# Analytics

Read the `tbtop-cms-analytics` skill before wiring any of this: the root view, `analytics.ts`, the queue
worker.

`go doc github.com/DiVotek/tbtop-cms/go/cms <name>` has the details of a `Config` field's type, an interface or a function.

## Site analytics

Page views and leads in GA4 and Meta, from the browser and the server, counted once.

**On by default**; the host's `Config.Analytics.Off` turns it off.

- `CMS.Track()`: Track measures the event e, such as a lead or a purchase
- `Config.Analytics.Edit`: Edit sees every event before it goes out, and may change it (add a param, drop the email); false drops it
- `Config.Analytics.Off`: Off turns analytics off
- `Config.Analytics.Skip`: Skip are event names (generate_lead, purchase…) Track drops
- `Track()`: Track is From(ctx).Track
- `VisitorOf()`: VisitorOf is the visitor of r, read from its cookies and headers
- `analytics.mode` (Settings → Site → Analytics; default `direct`): Mode. Pick one: with GTM the cms does not add GA4 or the Pixel itself, so nothing is counted twice
- `cms.analytics-settings` admin page: Analytics

### Google Analytics 4

Page views and events in GA4.

**Off** until `analytics.ga4_id` is filled in.

- `analytics.ga4_api_secret` (Settings → Site → Analytics): Measurement Protocol API secret. GA4 → Admin → Data streams → Measurement Protocol API secrets. Lets the server send leads and purchases. Stored encrypted
- `analytics.ga4_id` (Settings → Site → Analytics): Measurement ID

### Meta Pixel and Conversions API

Leads reach Meta ads even when the browser blocks the Pixel.

**Off** until `analytics.meta_pixel_id` is filled in.

- `analytics.meta_capi_token` (Settings → Site → Analytics): Conversions API access token. Events Manager → the pixel → Settings → Conversions API. Lets the server send events; Meta matches them with the browser's. Stored encrypted
- `analytics.meta_pixel_id` (Settings → Site → Analytics): Pixel ID
- `analytics.meta_test_code` (Settings → Site → Analytics): Test event code. From Events Manager → Test events, to check the server events; clear it afterwards

### Google Tag Manager

A marketer manages the tags; the server-side container is optional.

**Off** until `analytics.gtm_id` is filled in.

- `analytics.gtm_id` (Settings → Site → Analytics): Container ID
- `analytics.sgtm_url` (Settings → Site → Analytics): Server-side GTM URL. Optional. Server events go here instead of straight to GA4 and Meta

## Consent banner

Nothing is measured with cookies until the visitor agrees.

**Off by default**; `analytics.consent` turns it on.

- `CMS.ConsentOf()`: ConsentOf is the package-level ConsentOf for this cms
- `ConsentOf()`: ConsentOf is what r's visitor allows the site to do
- `analytics.consent` (Settings → Site → Analytics; default `false`): Ask visitors for consent. Required for visitors from the EU: nothing is measured with cookies until they agree. The site shows the banner with these texts
- `analytics.consent_accept` (Settings → Site → Analytics): Accept button
- `analytics.consent_policy_url` (Settings → Site → Analytics): Privacy policy URL
- `analytics.consent_reject` (Settings → Site → Analytics): Reject button
- `analytics.consent_text` (Settings → Site → Analytics): Banner text
- `analytics.consent_title` (Settings → Site → Analytics): Banner title

## Traffic sources

Each submission shows which campaign, ad or site its visitor came from.

- `SourcesPath()`: SourcesPath is the names of the arrivals in chain in order, "Google → ChatGPT", in the panel's locale
- `SourcesView()`: SourcesView lists the arrivals that led to the page's record, of kind and with its id in the route parameter param, in a card below the page; nothing without any
