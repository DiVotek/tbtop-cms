package cms

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/DiVotek/tbtop-cms/go/cms/richtext"
)

// apiLocales are the locales an API request may write (admin- or
// frontend-active, and the default) and the ones publish needs a name in
// (frontend-active).
type apiLocales struct {
	def              string
	writable, active []string
}

// keyed reports a non-empty map keyed by site locales only: a translatable
// value.
func (l apiLocales) keyed(m map[string]any) bool {
	for k := range m {
		if k != l.def && !slices.Contains(l.writable, k) && !slices.Contains(l.active, k) {
			return false
		}
	}

	return len(m) > 0
}

func newAPILocales(languages []LanguageRow) apiLocales {
	var l apiLocales
	for _, lang := range languages {
		if lang.IsDefault {
			l.def = lang.Locale
		}
	}
	for _, lang := range languages {
		if lang.IsAdminActive || lang.IsFrontendActive || lang.Locale == l.def {
			l.writable = append(l.writable, lang.Locale)
		}
		if lang.IsFrontendActive {
			l.active = append(l.active, lang.Locale)
		}
	}

	return l
}

// isoTime is an RFC 3339 time as Laravel's JSON gives it (+00:00); null when unset.
func isoTime(at *time.Time) any {
	if at == nil {
		return nil
	}

	return at.UTC().Format("2006-01-02T15:04:05-07:00")
}

// displayState is draft, scheduled, published or expired at now.
func displayState(p *PageRow, at time.Time) string {
	switch {
	case p.Status != "published":
		return "draft"
	case p.PublishedAt != nil && p.PublishedAt.After(at):
		return "scheduled"
	case p.UnpublishAt != nil && !p.UnpublishAt.After(at):
		return "expired"
	}

	return "published"
}

func blankAsNull(text string) any {
	if strings.TrimSpace(text) == "" {
		return nil
	}

	return text
}

// numericID is a media id as an integer; anything that is not a number is null.
func numericID(value any) any {
	if n, ok := mediaID(value).(int64); ok {
		return n
	}

	return nil
}

// apiPage is a page as the API returns it: its own attributes, its texts and
// SEO per locale with the locale's slug, its type fields, and where it lives
// per locale. preview_url is the signed draft link while the page is not live
// or has a draft. display_state is the site's: a draft does not change it.
func (c *CMS) apiPage(ctx context.Context, t blockTarget, stored []SlugRow, fields apiTypeFields, locales apiLocales, at time.Time) (*Object, error) {
	p, slugs := t.page, stored
	if t.page != t.live {
		slugs = t.draft.overSlugs(stored)
	}
	canPreview := t.draft != nil || canPreview(t.live, at)
	seo := p.Seo()
	translations, urls, previews := &Object{}, &Object{}, &Object{}
	for _, locale := range locales.writable {
		var slug *SlugRow
		for i := range slugs {
			if slugs[i].PageID == p.ID && slugs[i].Locale == locale {
				slug = &slugs[i]
			}
		}
		translations.Set(locale, apiTranslation(p, seo, locale, slug))
		var url any
		if slug != nil {
			url = c.absolute(c.urlPath(slug.Path, locale, locales.def))
		}
		urls.Set(locale, url)
		var preview any
		if slug != nil && canPreview {
			link, err := c.previewLink(ctx, slug.Path, locale, locales.def, t.draft != nil)
			if err != nil {
				return nil, err
			}
			preview = link
		}
		previews.Set(locale, preview)
	}
	var typeFields any = []any{}
	if stored := p.Fields(); len(stored) > 0 {
		typeFields = fields.present(stored)
	}
	var childType, image any
	if p.Type == categoryType {
		childType = c.childType(p)
	}
	if p.Image != nil {
		image = numericID(*p.Image)
	}

	return Obj(
		"id", p.ID, "parent_id", p.ParentID, "type", p.Type, "subtype", p.Subtype, "child_type", childType,
		"status", p.Status, "display_state", displayState(t.live, at),
		"published_at", isoTime(p.PublishedAt), "unpublish_at", isoTime(p.UnpublishAt),
		"is_indexable", p.IsIndexable, "image", image, "og_image", numericID(seo["og_image"]),
		"translations", translations, "fields", typeFields, "url", urls, "preview_url", previews,
		"created_at", isoTime(p.CreatedAt), "updated_at", isoTime(p.UpdatedAt),
		"external_id", p.ExternalID, "lock_version", p.LockVersion, "schema", c.apiSchema(p),
	), nil
}

func apiTranslation(p *PageRow, seo map[string]any, locale string, slug *SlugRow) *Object {
	out := &Object{}
	for _, key := range translationKeys() {
		switch key {
		case "slug":
			var v any
			if slug != nil {
				v = slug.Slug
			}
			out.Set(key, v)
		case "body":
			body := p.Translations("body")[locale]
			out.Set(key, blankAsNull(richtext.ToHTMLWith(body, richtext.StoredImages)))
		case "seo":
			s := &Object{}
			for _, seoKey := range seoKeys() {
				text, _ := asMap(seo[seoKey])[locale].(string)
				s.Set(seoKey, blankAsNull(text))
			}
			out.Set(key, s)
		default:
			text, _ := p.Translations(key)[locale].(string)
			out.Set(key, blankAsNull(text))
		}
	}

	return out
}
