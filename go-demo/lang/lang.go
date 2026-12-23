// Package lang is the demo's own strings, written in English where they go
// (a block's Label, a field's label) and worded per language in
// lang/{locale}.json, beside its words for cms strings ("tbtop-cms::…"): the
// admin shows them in the editor's language, rc.T on the site.
package lang

import "embed"

// Files are the demo's laravel-go translations (laravel.Options.Translations):
// its own texts, its words for a cms string ("tbtop-cms::forms.submit_failed") and
// its form fields' labels in validation errors.
//
//go:embed *.json
var Files embed.FS

// The demo's texts, each its English words.
const (
	FaqLabel       = "FAQ"
	FaqDescription = "A list of questions and answers; publishes a FAQPage schema.org node."
	FaqHeading     = "Heading"
	FaqQuestions   = "Questions"
	FaqQuestion    = "Question"
	FaqAnswer      = "Answer"
	CategoryHelp   = "Help"
	LandingLabel   = "Landing"
	ShopLabel      = "Shop"
	ShopCurrency   = "Currency"
)
