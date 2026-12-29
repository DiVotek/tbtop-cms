package cms

import (
	"context"
	"encoding/json"

	"go.laravel.com/head"
)

// mergeHead puts the page's seo prop into the response's <head>: Laravel
// renders it on the server for the first visit and Inertia keeps it on
// client visits, so crawlers read the title, description, canonical,
// hreflang alternates, Open Graph and JSON-LD without SSR. The frontend may
// still render its own head from the seo prop.
func mergeHead(ctx context.Context, seo map[string]any) {
	h := head.Head{
		Title:         asString(seo["title"]),
		TitleTemplate: "%s",
		Description:   asString(seo["description"]),
		Type:          asString(seo["ogType"]),
		SiteName:      asString(seo["siteName"]),
		TwitterCard:   asString(seo["twitterCard"]),
		Meta:          map[string]string{},
	}
	if canonical := asString(seo["canonical"]); canonical != "" {
		h.Canonical = head.CanonicalURL(canonical)
	}
	if seo["noindex"] == true {
		h.Robots = "noindex"
	}
	if url := asString(seo["ogImage"]); url != "" {
		img := head.Image{URL: url, Alt: asString(seo["ogImageAlt"])}
		if w, ok := seo["ogImageWidth"].(int64); ok {
			img.Width = int(w)
		}
		if hh, ok := seo["ogImageHeight"].(int64); ok {
			img.Height = int(hh)
		}
		h.Images = []head.Image{img}
	}
	for key, prop := range map[string]string{
		"og:title":                 "ogTitle",
		"og:description":           "ogDescription",
		"og:url":                   "ogUrl",
		"og:locale":                "ogLocale",
		"og:image:type":            "ogImageType",
		"article:published_time":   "articlePublishedTime",
		"article:modified_time":    "articleModifiedTime",
		"article:author":           "articleAuthor",
		"google-site-verification": "verificationGoogle",
		"msvalidate.01":            "verificationBing",
	} {
		if v := asString(seo[prop]); v != "" {
			h.Meta[key] = v
		}
	}
	// Meta holds one tag per name: a site with more languages gets the first.
	if alternates := orderedValues(seo["ogLocaleAlternates"]); len(alternates) > 0 {
		if v := asString(alternates[0]); v != "" {
			h.Meta["og:locale:alternate"] = v
		}
	}
	// hreflang only says something with a second language, and on page 2 and on
	// of an archive the alternates are other pages (pagedSeo).
	if alternates := orderedValues(seo["alternates"]); len(alternates) > 1 && seo["paged"] != true {
		for _, raw := range alternates {
			a := asMap(raw)
			h.Links = append(h.Links, head.Link{Rel: "alternate", Hreflang: asString(a["locale"]), Href: asString(a["url"])})
		}
		if x := asString(seo["xDefault"]); x != "" {
			h.Links = append(h.Links, head.Link{Rel: "alternate", Hreflang: "x-default", Href: x})
		}
	}
	if icon := asString(seo["favicon"]); icon != "" {
		h.Icons = []head.Icon{{Href: icon}}
	}
	for _, node := range orderedValues(seo["jsonLd"]) {
		if s, ok := newLDSchema(node); ok {
			h.Schemas = append(h.Schemas, s)
		}
	}
	head.Merge(ctx, h)
}

// ldSchema is a JSON-LD node as head renders it: head adds @context and
// @type, and refuses empty values, so both are dropped here.
type ldSchema struct {
	kind  string
	props any
}

func (s ldSchema) SchemaType() string           { return s.kind }
func (s ldSchema) MarshalJSON() ([]byte, error) { return marshal(s.props) }

func newLDSchema(node any) (ldSchema, bool) {
	plain, err := toJSONValue(node)
	if err != nil {
		return ldSchema{}, false
	}
	m, ok := plain.(map[string]any)
	if !ok {
		return ldSchema{}, false
	}
	kind, _ := m["@type"].(string)
	if kind == "" {
		return ldSchema{}, false
	}
	delete(m, "@type")
	delete(m, "@context")
	props, ok := dropEmpty(m)
	if !ok {
		props = map[string]any{}
	}

	return ldSchema{kind: kind, props: props}, true
}

// dropEmpty removes null, "" and empty lists or objects at any depth; false
// when nothing is left.
func dropEmpty(v any) (any, bool) {
	switch t := v.(type) {
	case nil:
		return nil, false
	case string:
		return t, t != ""
	case map[string]any:
		out := map[string]any{}
		for k, child := range t {
			if kept, ok := dropEmpty(child); ok {
				out[k] = kept
			}
		}

		return out, len(out) > 0
	case []any:
		var out []any
		for _, child := range t {
			if kept, ok := dropEmpty(child); ok {
				out = append(out, kept)
			}
		}

		return out, len(out) > 0
	}

	return v, true
}

var _ json.Marshaler = ldSchema{}
