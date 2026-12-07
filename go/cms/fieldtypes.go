package cms

import (
	"reflect"

	"github.com/DiVotek/tbtop/packages/go/admin"

	"github.com/DiVotek/tbtop-cms/go/cms/richtext"
)

func builtInFieldTypes() []FieldType {
	return []FieldType{Link{}, Richtext{}, Pages{}, Media{}, CollectionField{}}
}

// Pages is the pages field type: an ordered pick of pages (related posts, a
// featured list). On the wire it is a multiple, searchable select marked
// cmsField: pages; its prop is [{id, name, url}], the live pages with a name
// and a URL in the locale, in the picked order. Not translatable: one pick
// serves every locale. A port of PHP Pages + PageRefList.
type Pages struct{}

// Kind implements [FieldType].
func (Pages) Kind() string { return "pages" }

// Field implements [FieldType].
func (Pages) Field(s *admin.S, name string) *admin.SelectField {
	return s.Select(name).Multiple().Searchable()
}

// PageRef is one picked page as the site gets it.
type PageRef struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	URL  string `json:"url"`
}

// Resolve implements [FieldType].
func (Pages) Resolve(rc *ResolveContext, v Value, _ admin.Field) ([]PageRef, error) {
	ids := pageIDs(v.Raw())
	rc.prime(ids)
	out := []PageRef{}
	for _, id := range ids {
		page := rc.LivePage(id)
		url, ok := rc.PageURL(id)
		if page == nil || !ok {
			continue
		}
		name := pageName(page, rc.Locales.Locale, rc.Locales.Fallback)
		if name == "" {
			continue
		}
		out = append(out, PageRef{ID: formatNumber(float64(id)), Name: name, URL: url})
	}

	return out, nil
}

// pageIDs: positive ids (numbers or digit strings), first occurrence kept.
// Any other item, or a value that is not a list, is skipped.
func pageIDs(value any) []int64 {
	var out []int64
	for _, item := range asList(value) {
		id, ok := positiveID(item)
		if !ok {
			continue
		}
		dup := false
		for _, seen := range out {
			dup = dup || seen == id
		}
		if !dup {
			out = append(out, id)
		}
	}

	return out
}

// Richtext is the richtext field type: a Lexical document (or legacy HTML)
// stored per locale; its prop is the sanitized HTML.
type Richtext struct{}

// Kind implements [FieldType].
func (Richtext) Kind() string { return "richtext" }

// Field implements [FieldType].
func (Richtext) Field(s *admin.S, name string) *admin.RichtextField { return s.Richtext(name) }

// Resolve implements [FieldType].
func (Richtext) Resolve(_ *ResolveContext, v Value, _ admin.Field) (*string, error) {
	if v.IsBlank() {
		return nil, nil
	}
	html := richtext.ToHTML(v.Raw())
	if html == "" {
		return nil, nil
	}

	return &html, nil
}

// Media is the media field type, on admin's own media kind: s.Media("photo")
// in a form resolves through it. It stores an id (a list of ids when
// multiple); its prop is the URL (a list of URLs), missing and pathless
// items left out. Use rc.MediaImage(id) in a block's Resolve for a srcset.
type Media struct{}

// Kind implements [FieldType].
func (Media) Kind() string { return "media" }

// Field implements [FieldType].
func (Media) Field(s *admin.S, name string) *admin.MediaField { return s.Media(name) }

// PropType is the prop's type for f: one URL, or a list when multiple.
func (Media) PropType(f admin.Field) reflect.Type {
	if access(f).Option("multiple") == true {
		return reflect.TypeFor[[]string]()
	}

	return reflect.TypeFor[*string]()
}

// Resolve implements [FieldType].
func (Media) Resolve(rc *ResolveContext, v Value, f admin.Field) (any, error) {
	if access(f).Option("multiple") != true {
		url, ok := rc.MediaURL(v.Raw())
		if !ok {
			return nil, nil
		}

		return url, nil
	}
	urls := []string{}
	for _, item := range asList(v.Raw()) {
		if url, ok := rc.MediaURL(item); ok {
			urls = append(urls, url)
		}
	}

	return urls, nil
}
