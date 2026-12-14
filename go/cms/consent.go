package cms

import (
	"context"

	"go.laravel.com/web"
)

// ConsentCategory is what a visitor agrees to in the consent banner, the
// categories of Google's Consent Mode: analytics_storage for Analytics,
// ad_storage, ad_user_data and ad_personalization for Marketing. What a site
// needs to work (the session, the CSRF token, the consent choice itself)
// needs no consent and has no category.
type ConsentCategory string

const (
	// ConsentAnalytics is measuring the visit: GA4, page views, events.
	ConsentAnalytics ConsentCategory = "analytics"
	// ConsentMarketing is advertising and attribution: the Meta Pixel and
	// Conversions API, ad click ids, UTM tags kept with a lead.
	ConsentMarketing ConsentCategory = "marketing"
)

// Allows reports whether the visitor agreed to category.
//
//	if !cms.ConsentOf(r).Allows(cms.ConsentMarketing) {
//		return next(r) // keep nothing about where they came from
//	}
func (c Consent) Allows(category ConsentCategory) bool {
	switch category {
	case ConsentAnalytics:
		return c.Analytics
	case ConsentMarketing:
		return c.Marketing
	}

	return false
}

// ConsentOf is what r's visitor allows the site to do: their choice in the
// banner (ConsentCookie) when the site asks for consent (Settings →
// Analytics), everything when it does not. A visitor who has not chosen yet
// allows nothing. Check it before writing a cookie or keeping data that
// tracks the visitor; the cms's own analytics and traffic sources do. When
// the settings cannot be read, it allows nothing.
func ConsentOf(r *web.Request) Consent { return From(r).ConsentOf(r) }

// ConsentOf is the package-level ConsentOf for this cms.
func (c *CMS) ConsentOf(r *web.Request) Consent {
	required, err := rememberContent(r, c.store.content, "consent-required", func(ctx context.Context) (bool, error) {
		stored, err := c.store.settingsMap(ctx)

		return stored["analytics.consent"] == true, err
	})
	if err != nil {
		report(r, err, "reading whether the site asks for consent")

		return Consent{}
	}
	set := analyticsSettings{consentRequired: required}

	return set.consentOf(VisitorOf(r))
}
