package cms

import (
	"context"
	"strings"

	"github.com/DiVotek/tbtop/packages/go/admin"
	"go.laravel.com/crypt"
)

/* Settings → Analytics: the editor's IDs and keys, stored as analytics.*. */

const (
	// AnalyticsDirect: the cms puts GA4 (gtag.js) and the Meta Pixel on the
	// site itself.
	AnalyticsDirect = "direct"
	// AnalyticsGTM: the cms puts only Google Tag Manager on the site and
	// pushes its events to the dataLayer; the marketer sets the tags up in
	// the container.
	AnalyticsGTM = "gtm"
)

// analyticsSettings are the stored analytics.* settings, secrets opened.
type analyticsSettings struct {
	mode                             string
	ga4ID, ga4Secret                 string
	pixelID, capiToken, metaTestCode string
	gtmID, sgtmURL                   string
	consentRequired                  bool
	consentTexts                     map[string]map[string]string
}

// analyticsTexts are the consent banner's translatable texts.
var analyticsTexts = []string{"consent_title", "consent_text", "consent_accept", "consent_reject", "consent_policy_url"}

func (c *CMS) analyticsSettings(ctx context.Context) (analyticsSettings, error) {
	stored, err := c.store.settingsMap(ctx)
	if err != nil {
		return analyticsSettings{}, err
	}
	text := func(key string) string { return strings.TrimSpace(asString(stored["analytics."+key])) }
	secret := func(key string) (string, error) {
		sealed := text(key)
		if sealed == "" {
			return "", nil
		}

		return crypt.DecryptString(ctx, sealed)
	}
	set := analyticsSettings{
		mode: text("mode"), ga4ID: text("ga4_id"), pixelID: text("meta_pixel_id"), metaTestCode: text("meta_test_code"),
		gtmID: text("gtm_id"), sgtmURL: strings.TrimRight(text("sgtm_url"), "/"),
		consentRequired: stored["analytics.consent"] == true, consentTexts: map[string]map[string]string{},
	}
	if set.mode != AnalyticsGTM {
		set.mode = AnalyticsDirect
	}
	if set.ga4Secret, err = secret("ga4_api_secret"); err != nil {
		return set, err
	}
	if set.capiToken, err = secret("meta_capi_token"); err != nil {
		return set, err
	}
	for _, key := range analyticsTexts {
		for locale, v := range asMap(stored["analytics."+key]) {
			if s := asString(v); s != "" {
				if set.consentTexts[locale] == nil {
					set.consentTexts[locale] = map[string]string{}
				}
				set.consentTexts[locale][strings.TrimPrefix(key, "consent_")] = s
			}
		}
	}

	return set, nil
}

// measures is anything set up.
func (s analyticsSettings) measures() bool {
	if s.mode == AnalyticsGTM {
		return s.gtmID != "" || s.sgtmURL != ""
	}

	return s.ga4ID != "" || s.pixelID != ""
}

// consentOf is what the server may do for v: everything when the site does
// not ask for consent.
func (s analyticsSettings) consentOf(v Visitor) Consent {
	if !s.consentRequired {
		return Consent{Decided: true, Analytics: true, Marketing: true}
	}

	return v.Consent
}

// serverTargets are where the server sends an event: a server-side GTM
// takes it alone (it forwards to GA4 and Meta itself), else GA4 and Meta
// directly when their keys are set and the visitor consented.
func (s analyticsSettings) serverTargets(consent Consent) []string {
	if s.mode == AnalyticsGTM && s.sgtmURL != "" {
		if consent.Analytics || consent.Marketing {
			return []string{"sgtm"}
		}

		return nil
	}
	var out []string
	if s.ga4ID != "" && s.ga4Secret != "" && consent.Analytics {
		out = append(out, "ga4")
	}
	if s.pixelID != "" && s.capiToken != "" && consent.Marketing {
		out = append(out, "meta")
	}

	return out
}

func (c *CMS) analyticsSettingsPage() *admin.Page {
	return &admin.Page{
		Path: "cms/analytics-settings", Name: "cms.analytics-settings", Title: "Analytics",
		TitleFn: trFn("settings.analytics.title"),
		Nav: &admin.NavEntry{
			Label: "Analytics", LabelFn: navFn("settings.analytics.title"), Group: "Settings", Icon: "chart-line", Order: 45,
		},
		View: func(s *admin.S, ctx *admin.PageCtx) (admin.Node, error) {
			spec, err := c.analyticsSettingsSpec(s, ctx.Ctx)
			if err != nil {
				return nil, err
			}

			return spec.form.view(s, ctx, spec.formName, spec.body)
		},
	}
}

// analyticsSettingsSpec is the page's form: mode, Google, Meta, GTM, consent.
func (c *CMS) analyticsSettingsSpec(s *admin.S, ctx *admin.Ctx) (settingsSpec, error) {
	t := func(key string) string { return tr(ctx, "settings.analytics."+key) }
	notGTM, noConsent := admin.CondNeq("mode", AnalyticsGTM), admin.CondNeq("consent", true)
	nodes := []admin.Node{
		s.Section(
			s.Radio("mode").Label(t("fields.mode")).Default(AnalyticsDirect).Options(
				admin.Opt(AnalyticsDirect, t("modes.direct")), admin.Opt(AnalyticsGTM, t("modes.gtm")),
			).HelperText(t("helpers.mode")),
		).Title(t("sections.mode")).Variant("card"),
		s.Section(
			s.Text("ga4_id").Label(t("fields.ga4_id")).Placeholder("G-XXXXXXXXXX").Rules("nullable", "max:32", "regex:/^G-[A-Z0-9]+$/"),
			s.Password("ga4_api_secret").Secret().Clearable().Label(t("fields.ga4_api_secret")).Rules("max:255").
				HelperText(t("helpers.ga4_api_secret")),
		).Title("Google Analytics 4").Variant("card"),
		s.Section(
			s.Text("meta_pixel_id").Label(t("fields.meta_pixel_id")).Rules("nullable", "max:32", "regex:/^[0-9]+$/"),
			s.Password("meta_capi_token").Secret().Clearable().Label(t("fields.meta_capi_token")).Rules("max:512").
				HelperText(t("helpers.meta_capi_token")),
			s.Text("meta_test_code").Label(t("fields.meta_test_code")).Rules("nullable", "max:32").
				HelperText(t("helpers.meta_test_code")),
		).Title("Meta").Variant("card"),
		s.Section(
			s.Text("gtm_id").Label(t("fields.gtm_id")).Placeholder("GTM-XXXXXXX").Rules("nullable", "max:32", "regex:/^GTM-[A-Z0-9]+$/").HiddenIf(notGTM),
			s.Text("sgtm_url").Label(t("fields.sgtm_url")).Placeholder("https://sgtm.example.com").Rules("nullable", "url", "max:255").
				HelperText(t("helpers.sgtm_url")).HiddenIf(notGTM),
		).Title("Google Tag Manager").Description(t("helpers.gtm")).Variant("card"),
		s.Section(
			s.Checkbox("consent").Label(t("fields.consent")).HelperText(t("helpers.consent")),
			s.Text("consent_title").Label(t("fields.consent_title")).Translatable().Rules("nullable", "max:255").HiddenIf(noConsent),
			s.Textarea("consent_text").Label(t("fields.consent_text")).Translatable().Rules("nullable", "max:2000").HiddenIf(noConsent),
			s.Text("consent_accept").Label(t("fields.consent_accept")).Translatable().Rules("nullable", "max:64").HiddenIf(noConsent),
			s.Text("consent_reject").Label(t("fields.consent_reject")).Translatable().Rules("nullable", "max:64").HiddenIf(noConsent),
			s.Text("consent_policy_url").Label(t("fields.consent_policy_url")).Translatable().Rules("nullable", "max:2048").HiddenIf(noConsent),
		).Title(t("sections.consent")).Variant("card"),
	}

	return c.fieldsSettingsSpec(s, ctx, "analytics", t("title"), "analyticsSettings", t("subtitle"), nodes)
}
