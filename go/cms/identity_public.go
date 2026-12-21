package cms

// Identity is who runs the site (Settings → SEO → Identity, the
// seo.identity.* settings), in the locale being rendered: the same values the
// site's JSON-LD identity node claims, so a contacts block, a map or a
// footer shows what search engines read. Read it with [ResolveContext.Identity].
type Identity struct {
	// Kind is seo.identity.type: none, person, organization, online_store or
	// local_business.
	Kind string `json:"kind"`
	// SchemaType is the schema.org type (Organization, Restaurant…); "" for none.
	SchemaType string `json:"schemaType"`
	// Name is seo.identity.name, else site.name, in the rendered locale, else
	// the default one.
	Name string `json:"name"`
	// LegalName is set for an organisation only.
	LegalName string `json:"legalName,omitempty"`
	// Logo is the identity logo, else the site logo, as an absolute URL; an
	// organisation only.
	Logo string `json:"logo,omitempty"`
	// Address is set for an organisation with a street or a locality.
	Address *PostalAddress `json:"address,omitempty"`
	// Geo is set for a local business with valid coordinates.
	Geo *GeoPoint `json:"geo,omitempty"`
	// OpeningHours are a local business's valid rows; empty otherwise.
	OpeningHours []OpeningHours `json:"openingHours"`
}

// PostalAddress is the identity's address; translatable parts are in the
// rendered locale, falling back to the default one.
type PostalAddress struct {
	Street     string `json:"street,omitempty"`
	Locality   string `json:"locality,omitempty"`
	Region     string `json:"region,omitempty"`
	PostalCode string `json:"postalCode,omitempty"`
	// Country is an ISO 3166-1 alpha-2 code (UA); "" when the stored one is not.
	Country string `json:"country,omitempty"`
}

// GeoPoint is a latitude and longitude in degrees.
type GeoPoint struct {
	Latitude  float64 `json:"latitude"`
	Longitude float64 `json:"longitude"`
}

// OpeningHours is one row of opening hours: the days it covers, in week
// order (Monday…Sunday), and its HH:MM times.
type OpeningHours struct {
	Days   []string `json:"days"`
	Opens  string   `json:"opens"`
	Closes string   `json:"closes"`
}

// IsOrganisation is true for an organization, online store or local business.
func (i Identity) IsOrganisation() bool { return isOrganisationKind(i.Kind) }

// Identity is the site's identity in this request's locale, read once per
// request.
func (rc *ResolveContext) Identity() Identity {
	return rc.identity.get(rc, "", func() Identity {
		settings, err := rc.site.frontendSettings(rc)
		if err != nil {
			report(rc, err, "reading the site identity")
		}

		return newSiteIdentity(rc.site, rc, settings).public(rc.Locales)
	})
}

func (i siteIdentity) public(locales Locales) Identity {
	out := Identity{Kind: i.kind(), SchemaType: i.schemaType(), Name: i.name(), OpeningHours: []OpeningHours{}}
	if !i.isOrganisation() {
		return out
	}
	out.LegalName = i.str("seo.identity.legal_name")
	out.Logo = i.logo()
	out.Address = i.postalAddress(locales)
	if i.kind() != "local_business" {
		return out
	}
	out.Geo = i.geoPoint()
	out.OpeningHours = i.openingHourRows()

	return out
}
