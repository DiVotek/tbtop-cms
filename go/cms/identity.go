package cms

import (
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// siteIdentityTypes are the Organization kinds of seo.identity.type.
var organisationTypes = []string{"organization", "online_store", "local_business"}

var businessSubtypes = []string{
	"LocalBusiness", "AutoRepair", "ElectronicsStore", "Store", "ProfessionalService",
	"HomeAndConstructionBusiness", "MedicalBusiness", "Dentist", "LegalService",
	"FinancialService", "BeautySalon", "Restaurant", "CafeOrCoffeeShop",
	"LodgingBusiness", "SportsActivityLocation",
}

var weekDays = []string{"Monday", "Tuesday", "Wednesday", "Thursday", "Friday", "Saturday", "Sunday"}

var (
	subtypePattern = regexp.MustCompile(`^[A-Z][A-Za-z]+$`)
	timePattern    = regexp.MustCompile(`^(?:[01]\d|2[0-3]):[0-5]\d$`)
	countryPattern = regexp.MustCompile(`^[A-Z]{2}$`)
)

// siteIdentity is who runs the site (seo.identity.*): the JSON-LD identity node
// and the Article author and publisher.
type siteIdentity struct {
	c        *CMS
	rc       *ResolveContext
	settings map[string]any
}

func newSiteIdentity(c *CMS, rc *ResolveContext, settings map[string]any) siteIdentity {
	return siteIdentity{c: c, rc: rc, settings: settings}
}

func (i siteIdentity) str(key string) string { return strings.TrimSpace(asString(i.settings[key])) }

func (i siteIdentity) kind() string {
	if s, ok := i.settings["seo.identity.type"].(string); ok {
		return s
	}

	return "none"
}

// id is the base URL + "#identity", no slash before the #.
func (i siteIdentity) id() string { return i.c.baseURL() + "#identity" }

func (i siteIdentity) isOrganisation() bool { return isOrganisationKind(i.kind()) }

func isOrganisationKind(kind string) bool { return slices.Contains(organisationTypes, kind) }

func schemaTypeFor(kind string) string {
	switch kind {
	case "none":
		return ""
	case "person":
		return "Person"
	case "online_store":
		return "OnlineStore"
	case "local_business":
		return businessSubtypes[0]
	}

	return "Organization"
}

func (i siteIdentity) schemaType() string {
	if i.kind() != "local_business" {
		return schemaTypeFor(i.kind())
	}
	subtype := i.str("seo.identity.subtype")
	if subtype == "other" {
		subtype = i.str("seo.identity.subtype_custom")
	}
	if slices.Contains(businessSubtypes, subtype) || subtypePattern.MatchString(subtype) {
		return subtype
	}

	return businessSubtypes[0]
}

// name is seo.identity.name, else site.name, each in the rendered locale,
// else the default one.
func (i siteIdentity) name() string {
	locales := i.rc.Locales

	return orString(strings.TrimSpace(localizedWithFallback(i.settings["seo.identity.name"], locales.Locale, locales.Fallback)),
		siteNameIn(i.settings, locales))
}

// logo is seo.identity.logo, else the site logo, absolute.
func (i siteIdentity) logo() string {
	id, ok := i.settings["seo.identity.logo"].(string)
	if !ok || id == "" {
		id, _ = i.settings["site.logo"].(string)
	}
	if id == "" {
		return ""
	}
	url, ok := i.rc.MediaURL(id)
	if !ok {
		return ""
	}

	return i.c.absoluteMediaURL(url)
}

// author is the Article author: the identity, @id-linked to its node.
func (i siteIdentity) author() *Object {
	schemaType, name := i.schemaType(), i.name()
	if name == "" || schemaType == "" || !(i.kind() == "person" || i.isOrganisation()) {
		return nil
	}

	return Obj("@type", schemaType, "name", name, "@id", i.id())
}

// publisher is the Article publisher: an Organization identity only.
func (i siteIdentity) publisher() *Object {
	schemaType, name := i.schemaType(), i.name()
	if !i.isOrganisation() || schemaType == "" || name == "" {
		return nil
	}
	node := Obj("@type", schemaType, "name", name, "url", i.c.absolute("/"))
	if logo := i.logo(); logo != "" {
		node.Set("logo", logo)
	}

	return node.Set("@id", i.id())
}

// node is the site's identity node; nil for type none or no name.
func (i siteIdentity) node(locales Locales) *Object {
	kind, name := i.kind(), i.name()
	if kind == "none" || name == "" {
		return nil
	}
	node := Obj("@context", "https://schema.org", "@type", i.schemaType(), "@id", i.id(), "name", name, "url", i.c.absolute("/"))
	if i.isOrganisation() {
		if logo := i.logo(); logo != "" {
			node.Set("logo", logo)
		}
	}
	contacts := i.c.siteContacts(i.rc)
	i.properties(node, locales, contacts)
	sameAs := []any{}
	for _, social := range contacts.socials {
		if profileURLValid(social.href) {
			sameAs = append(sameAs, social.href)
		}
	}
	if len(sameAs) > 0 {
		node.Set("sameAs", sameAs)
	}

	return node
}

func (i siteIdentity) properties(node *Object, locales Locales, contacts siteContacts) {
	if !i.isOrganisation() {
		return
	}
	set := func(key, value string) {
		if value != "" {
			node.Set(key, value)
		}
	}
	set("legalName", i.str("seo.identity.legal_name"))
	if len(contacts.phones) > 0 {
		set("telephone", contacts.phones[0])
	}
	if len(contacts.emails) > 0 {
		set("email", contacts.emails[0])
	}
	if address := i.address(locales); address != nil {
		node.Set("address", address)
	}
	if i.kind() != "local_business" {
		return
	}
	if geo := i.geo(); geo != nil {
		node.Set("geo", geo)
	}
	if hours := i.openingHours(); len(hours) > 0 {
		node.Set("openingHoursSpecification", hours)
	}
}

func (i siteIdentity) address(locales Locales) *Object {
	a := i.postalAddress(locales)
	if a == nil {
		return nil
	}
	node := Obj("@type", "PostalAddress")
	for _, kv := range [][2]string{
		{"streetAddress", a.Street},
		{"addressLocality", a.Locality},
		{"addressRegion", a.Region},
		{"postalCode", a.PostalCode},
		{"addressCountry", a.Country},
	} {
		if kv[1] != "" {
			node.Set(kv[0], kv[1])
		}
	}

	return node
}

// postalAddress is nil without a street and a locality.
func (i siteIdentity) postalAddress(locales Locales) *PostalAddress {
	translated := func(key string) string {
		return localizedWithFallback(i.settings[key], locales.Locale, locales.Fallback)
	}
	street, locality := translated("seo.identity.address.street"), translated("seo.identity.address.locality")
	if street == "" && locality == "" {
		return nil
	}
	country := strings.ToUpper(i.str("seo.identity.address.country"))
	if !countryPattern.MatchString(country) {
		country = ""
	}

	return &PostalAddress{
		Street:     street,
		Locality:   locality,
		Region:     translated("seo.identity.address.region"),
		PostalCode: i.str("seo.identity.address.postal_code"),
		Country:    country,
	}
}

func numeric(v any) (float64, bool) {
	switch n := v.(type) {
	case float64:
		return n, true
	case string:
		f, err := strconv.ParseFloat(strings.TrimSpace(n), 64)

		return f, err == nil
	}

	return 0, false
}

func (i siteIdentity) geo() *Object {
	p := i.geoPoint()
	if p == nil {
		return nil
	}

	return Obj("@type", "GeoCoordinates", "latitude", p.Latitude, "longitude", p.Longitude)
}

func (i siteIdentity) geoPoint() *GeoPoint {
	lat, ok1 := numeric(i.settings["seo.identity.geo.latitude"])
	lng, ok2 := numeric(i.settings["seo.identity.geo.longitude"])
	if !ok1 || !ok2 || math.Abs(lat) > 90 || math.Abs(lng) > 180 {
		return nil
	}

	return &GeoPoint{Latitude: lat, Longitude: lng}
}

func (i siteIdentity) openingHours() []any {
	specs := []any{}
	for _, row := range i.openingHourRows() {
		days := make([]any, len(row.Days))
		for d, day := range row.Days {
			days[d] = "https://schema.org/" + day
		}
		specs = append(specs, Obj("@type", "OpeningHoursSpecification", "dayOfWeek", days, "opens", row.Opens, "closes", row.Closes))
	}

	return specs
}

// openingHourRows are the rows with a day and valid times.
func (i siteIdentity) openingHourRows() []OpeningHours {
	rows := []OpeningHours{}
	for _, raw := range orderedValues(i.settings["seo.identity.opening_hours"]) {
		row, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		picked := orderedValues(row["days"])
		days := []string{}
		for _, day := range weekDays {
			if slices.Contains(picked, any(day)) {
				days = append(days, day)
			}
		}
		opens, _ := row["opens"].(string)
		closes, _ := row["closes"].(string)
		if len(days) == 0 || !timePattern.MatchString(opens) || !timePattern.MatchString(closes) {
			continue
		}
		rows = append(rows, OpeningHours{Days: days, Opens: opens, Closes: closes})
	}

	return rows
}

// profileURLValid: an absolute http(s) URL with a host.
func profileURLValid(href string) bool {
	return externalIsValid(href) && (strings.HasPrefix(href, "https://") || strings.HasPrefix(href, "http://"))
}
