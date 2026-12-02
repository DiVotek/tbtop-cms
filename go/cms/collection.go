package cms

import (
	"github.com/DiVotek/tbtop/packages/go/admin"
)

// CollectionField is the collection field type: entries picked from a
// collection. It resolves in slice 7 (collections); until then a list
// resolves to [] and a single pick to null.
type CollectionField struct{}

func (CollectionField) Kind() string { return "collection" }

func (CollectionField) Field(_ *admin.S, name string) admin.Field {
	return admin.NewCustomField("collection", name)
}

func (CollectionField) Resolve(_ *ResolveContext, _ Value, f admin.Field) (any, error) {
	if access(f).Option("single") == true {
		return nil, nil
	}

	return []any{}, nil
}

// siteContacts are the built-in phones, emails and socials collections: the
// identity node reads the first phone and email and the social hrefs.
type siteContacts struct {
	phones, emails, socials []string
}

// siteContacts reads the contacts collections (slice 7); none until then.
func (c *CMS) siteContacts(rc *ResolveContext) siteContacts { return siteContacts{} }

// contactLines are the "- Phone: …" lines of the about section and
// llms.txt (slice 7: contacts collections); none until then.
func (c *CMS) contactLines(rc *ResolveContext) []string { return nil }
