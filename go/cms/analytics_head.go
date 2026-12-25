package cms

import (
	"context"
	_ "embed"
	"encoding/json"
	"html"
	"html/template"
	neturl "net/url"
	"slices"
	"strings"

	"go.laravel.com/vite"
)

/* {{cmsAnalytics}}: the root view's tags, first in <head>. Consent Mode
defaults are set before any tag loads, from the consent cookie, so a visitor
who has not agreed is never measured with cookies; then gtag.js and the Pixel
(direct) or the GTM container (gtm). window.cmsAnalytics hands the setup to
the site's TS helper. */

// analyticsPrivateJS keeps Config.Analytics.PrivateParams out of what the tags
// send; it runs before them. Checked against the real gtag.js and
// fbevents.js, both on a full load and on Inertia's visits.
//
//go:embed analytics_private.js
var analyticsPrivateJS string

// analyticsHead is the root view's analytics tags; "" when analytics is off
// or nothing is set up.
func (c *CMS) analyticsHead(ctx context.Context) template.HTML {
	if c.cfg.Analytics.Off {
		return ""
	}
	set, err := c.analyticsSettings(ctx)
	if err != nil {
		report(ctx, err, "reading the analytics settings")

		return ""
	}
	if !set.measures() {
		return ""
	}

	return template.HTML(renderAnalyticsHead(set, vite.CSPNonce(ctx), c.cfg.Analytics))
}

// analyticsSetup is window.cmsAnalytics: what the TS helper reads.
type analyticsSetup struct {
	Mode    string                       `json:"mode"`
	GA4     string                       `json:"ga4,omitempty"`
	Pixel   string                       `json:"pixel,omitempty"`
	GTM     string                       `json:"gtm,omitempty"`
	Skip    []string                     `json:"skip"`
	Private []string                     `json:"private,omitempty"`
	Consent analyticsConsentSetup        `json:"consent"`
	Texts   map[string]map[string]string `json:"texts"`
}

type analyticsConsentSetup struct {
	Required bool   `json:"required"`
	Cookie   string `json:"cookie"`
}

func renderAnalyticsHead(set analyticsSettings, nonce string, cfg AnalyticsConfig) string {
	setup := analyticsSetup{
		Mode: set.mode, Skip: nonNil(cfg.Skip), Private: cfg.PrivateParams, Texts: set.consentTexts,
		Consent: analyticsConsentSetup{Required: set.consentRequired, Cookie: ConsentCookie},
	}
	if set.mode == AnalyticsGTM {
		setup.GTM = set.gtmID
	} else {
		setup.GA4, setup.Pixel = set.ga4ID, set.pixelID
	}
	// json.Marshal escapes <, > and &: safe inside a script.
	raw, _ := json.Marshal(setup)
	open := "<script>"
	if nonce != "" {
		open = `<script nonce="` + html.EscapeString(nonce) + `">`
	}
	var b strings.Builder
	b.WriteString(open)
	b.WriteString("window.dataLayer=window.dataLayer||[];function gtag(){dataLayer.push(arguments);}")
	b.WriteString("window.cmsAnalytics=" + string(raw) + ";")
	// The visitor's choice from the cookie; granted everywhere when the
	// site does not ask.
	b.WriteString(`(function(a){var m=document.cookie.match(new RegExp("(?:^|; )"+a.consent.cookie+"=([^;]*)")),v=m?decodeURIComponent(m[1]):"",p=v.split("."),` +
		`an=!a.consent.required||p.indexOf("analytics")>=0,mk=!a.consent.required||p.indexOf("marketing")>=0,g=function(x){return x?"granted":"denied"};` +
		`a.state={decided:!a.consent.required||v!=="",analytics:an,marketing:mk};` +
		`gtag("consent","default",{analytics_storage:g(an),ad_storage:g(mk),ad_user_data:g(mk),ad_personalization:g(mk),wait_for_update:500});})(window.cmsAnalytics);`)
	private := len(cfg.PrivateParams) > 0
	if private {
		b.WriteString("\n" + analyticsPrivateJS)
	}
	b.WriteString("</script>")
	js := func(s string) string { q, _ := json.Marshal(s); return string(q) }
	switch {
	case set.mode == AnalyticsGTM && set.gtmID != "":
		b.WriteString(open)
		b.WriteString(`(function(w,d,s,l,i){w[l].push({"gtm.start":new Date().getTime(),event:"gtm.js"});var f=d.getElementsByTagName(s)[0],j=d.createElement(s);` +
			`j.async=true;j.src="https://www.googletagmanager.com/gtm.js?id="+encodeURIComponent(i);f.parentNode.insertBefore(j,f);})(window,document,"script","dataLayer",` + js(set.gtmID) + ");")
		b.WriteString("</script>")
	case set.mode == AnalyticsDirect:
		if set.ga4ID != "" {
			src := "https://www.googletagmanager.com/gtag/js?id=" + neturl.QueryEscape(set.ga4ID)
			b.WriteString(strings.Replace(open, "<script", `<script async src="`+html.EscapeString(src)+`"`, 1) + "</script>")
			b.WriteString(open + `gtag("js",new Date());gtag("config",` + js(set.ga4ID) + ");</script>")
		}
		if set.pixelID != "" {
			b.WriteString(open)
			b.WriteString(`!function(f,b,e,v,n,t,s){if(f.fbq)return;n=f.fbq=function(){if(window.cmsAnalytics.heldPixel&&window.cmsAnalytics.heldPixel(arguments))return;n.callMethod?n.callMethod.apply(n,arguments):n.queue.push(arguments)};` +
				`if(!f._fbq)f._fbq=n;n.push=n;n.loaded=!0;n.version="2.0";n.queue=[];t=b.createElement(e);t.async=!0;t.src=v;s=b.getElementsByTagName(e)[0];` +
				`s.parentNode.insertBefore(t,s)}(window,document,"script","https://connect.facebook.net/en_US/fbevents.js");`)
			b.WriteString(`if(!window.cmsAnalytics.state.marketing)fbq("consent","revoke");`)
			if private {
				b.WriteString("window.cmsAnalytics.holdPixel();")
			}
			b.WriteString(`fbq("init",` + js(set.pixelID) + `);fbq("track","PageView");`)
			b.WriteString("</script>")
		}
	}

	return b.String()
}

// withoutPrivateParams is the address raw without PrivateParams.
func (a AnalyticsConfig) withoutPrivateParams(raw string) string {
	base, rest, found := strings.Cut(raw, "?")
	if !found || len(a.PrivateParams) == 0 {
		return raw
	}
	query, fragment, _ := strings.Cut(rest, "#")
	kept := slices.DeleteFunc(strings.Split(query, "&"), func(pair string) bool {
		name, _, _ := strings.Cut(pair, "=")

		return slices.Contains(a.PrivateParams, name)
	})
	if len(kept) > 0 {
		base += "?" + strings.Join(kept, "&")
	}
	if fragment != "" {
		base += "#" + fragment
	}

	return base
}
