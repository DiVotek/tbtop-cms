package cms

import (
	"strings"

	"github.com/DiVotek/tbtop/packages/go/admin"
)

/* The identity settings page: who runs the site (seo.identity.*), behind the
JSON-LD Organization, LocalBusiness or Person node of every page. Its own
settings group "identity", so the API and MCP read and write it as any other
group, through the same rules. A field of a section the chosen type hides
keeps its stored value. */

// identitySettingKeys are field → settings key; the name and logo fall back
// to the site's and have no field (a stored value still resolves).
var identitySettingKeys = [][2]string{
	{"identity_type", "seo.identity.type"},
	{"identity_legal_name", "seo.identity.legal_name"},
	{"identity_street", "seo.identity.address.street"},
	{"identity_locality", "seo.identity.address.locality"},
	{"identity_region", "seo.identity.address.region"},
	{"identity_postal_code", "seo.identity.address.postal_code"},
	{"identity_country", "seo.identity.address.country"},
	{"identity_subtype", "seo.identity.subtype"},
	{"identity_subtype_custom", "seo.identity.subtype_custom"},
	{"identity_opening_hours", "seo.identity.opening_hours"},
	{"identity_latitude", "seo.identity.geo.latitude"},
	{"identity_longitude", "seo.identity.geo.longitude"},
}

// identityTypes are the values of seo.identity.type.
var identityTypes = []string{"none", "organization", "person", "online_store", "local_business"}

// customBusinessSubtype picks the custom schema.org type of a local business.
const customBusinessSubtype = "other"

func (c *CMS) identitySettingsPage() *admin.Page {
	return &admin.Page{
		Path: "cms/identity-settings", Name: "cms.identity-settings", Title: "Identity", TitleFn: trFn("settings.seo.tabs.identity"),
		View: func(s *admin.S, ctx *admin.PageCtx) (admin.Node, error) {
			spec := c.identitySettingsSpec(s, ctx.Ctx)

			return spec.form.view(s, ctx, spec.formName, spec.body)
		},
	}
}

func (c *CMS) identitySettingsSpec(s *admin.S, ctx *admin.Ctx) settingsSpec {
	form := settingsForm{c: c, fields: identitySettingKeys, defaults: map[string]any{
		"identity_type": "none", "identity_subtype": businessSubtypes[0],
	}}
	t := func(key string) string { return tr(ctx, key) }
	types := make([]admin.Choice, len(identityTypes))
	for i, kind := range identityTypes {
		types[i] = admin.Opt(kind, t("settings.seo.identity_type."+kind))
	}
	body := s.Stack(
		s.Select("identity_type").Label(t("settings.seo.fields.identity_type")).Options(types...).
			HelperText(t("settings.seo.helpers.identity_type")).Rules("nullable", "in:"+strings.Join(identityTypes, ",")),
		muted(s, t("settings.seo.helpers.identity_contacts")),
		s.Section(identityOrganisationFields(s, t)...).Title(t("settings.seo.sections.identity_organization")).Variant("card").HiddenIf(notOrganisation),
		s.Section(identityBusinessFields(s, t)...).Title(t("settings.seo.sections.identity_local_business")).Variant("card").HiddenIf(notBusiness),
	)

	return settingsSpec{key: "identity", label: t("settings.seo.tabs.identity"), formName: "identitySettings", form: form, body: body}
}

// The identity types a card of the form does not apply to: it is hidden with
// its fields.
var (
	notOrganisation = admin.CondNotIn("identity_type", "organization", "online_store", "local_business")
	notBusiness     = admin.CondNeq("identity_type", "local_business")
)

// identityOrganisationFields are an organisation's legal name and address;
// street and city are required for a local business, in the default locale.
func identityOrganisationFields(s *admin.S, t func(string) string) []admin.Node {
	business := admin.CondEq("identity_type", "local_business")

	return []admin.Node{
		s.Text("identity_legal_name").Label(t("settings.seo.fields.identity_legal_name")).Rules("max:255").HiddenIf(notOrganisation),
		muted(s, t("settings.seo.helpers.identity_address")),
		s.Text("identity_street").Label(t("settings.seo.fields.identity_street")).Translatable().
			RequiredIf(business).Rules("max:255").HiddenIf(notOrganisation),
		s.Text("identity_locality").Label(t("settings.seo.fields.identity_locality")).Translatable().
			RequiredIf(business).Rules("max:255").HiddenIf(notOrganisation),
		s.Text("identity_region").Label(t("settings.seo.fields.identity_region")).Translatable().
			Rules("max:255").HiddenIf(notOrganisation),
		s.Text("identity_postal_code").Label(t("settings.seo.fields.identity_postal_code")).Rules("max:20").HiddenIf(notOrganisation),
		s.Text("identity_country").Label(t("settings.seo.fields.identity_country")).Placeholder("UA").
			HelperText(t("settings.seo.helpers.identity_country")).Rules("nullable", "regex:/^[A-Za-z]{2}$/").HiddenIf(notOrganisation),
	}
}

// identityBusinessFields are a local business's schema.org type, opening
// hours and coordinates.
func identityBusinessFields(s *admin.S, t func(string) string) []admin.Node {
	subtypes := make([]admin.Choice, 0, len(businessSubtypes)+1)
	for _, subtype := range businessSubtypes {
		subtypes = append(subtypes, admin.Opt(subtype, subtype))
	}
	subtypes = append(subtypes, admin.Opt(customBusinessSubtype, t("settings.seo.identity_subtype_other")))
	days := make([]admin.Choice, len(weekDays))
	for i, day := range weekDays {
		days[i] = admin.Opt(day, t("settings.seo.days."+strings.ToLower(day)))
	}

	return []admin.Node{
		s.Select("identity_subtype").Label(t("settings.seo.fields.identity_subtype")).Options(subtypes...).
			HelperText(t("settings.seo.helpers.identity_subtype")).
			Rules("nullable", "in:"+strings.Join(append(append([]string{}, businessSubtypes...), customBusinessSubtype), ",")).HiddenIf(notBusiness),
		s.Text("identity_subtype_custom").Label(t("settings.seo.fields.identity_subtype_custom")).Placeholder("Bakery").
			HelperText(t("settings.seo.helpers.identity_subtype_custom")).
			RequiredIf(admin.CondEq("identity_subtype", customBusinessSubtype)).Rules("nullable", "regex:/"+subtypePattern.String()+"/").
			HiddenIf(admin.CondAny(notBusiness, admin.CondNeq("identity_subtype", customBusinessSubtype))),
		s.Repeater("identity_opening_hours").Label(t("settings.seo.fields.identity_opening_hours")).
			HelperText(t("settings.seo.helpers.identity_opening_hours")).HiddenIf(notBusiness).Fields(
			s.Select("days").Label(t("settings.seo.fields.identity_days")).Multiple().Options(days...).Required().
				Rules("in:"+strings.Join(weekDays, ",")),
			s.Time("opens").Label(t("settings.seo.fields.identity_opens")).Required().Rules("date_format:H:i"),
			s.Time("closes").Label(t("settings.seo.fields.identity_closes")).Required().Rules("date_format:H:i"),
		),
		s.Number("identity_latitude").Label(t("settings.seo.fields.identity_latitude")).Step("any").
			HelperText(t("settings.seo.helpers.identity_geo")).Rules("nullable", "numeric", "between:-90,90").HiddenIf(notBusiness),
		s.Number("identity_longitude").Label(t("settings.seo.fields.identity_longitude")).Step("any").
			Rules("nullable", "numeric", "between:-180,180").HiddenIf(notBusiness),
	}
}
