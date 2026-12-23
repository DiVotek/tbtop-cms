// Package lang is the demo's own strings: a key per text, one dictionary per
// language, given to the cms as cms.Config.Lang. The FAQ block writes keys
// where its texts go; the admin shows them in the editor's language.
package lang

import (
	"embed"

	"github.com/DiVotek/tbtop-cms/go/cms"
)

// Files are the demo's laravel-go translations (laravel.Options.Translations):
// its words for a cms string ("cms::forms.submit_failed") and for its form
// fields' labels in validation errors.
//
//go:embed *.json
var Files embed.FS

const (
	FaqLabel       = "blocks.faq.label"
	FaqDescription = "blocks.faq.description"
	FaqHeading     = "blocks.faq.heading"
	FaqQuestions   = "blocks.faq.questions"
	FaqQuestion    = "blocks.faq.question"
	FaqAnswer      = "blocks.faq.answer"
	// CategoryContent is a block category: blocks group by the key, the
	// group's title is translated.
	CategoryContent = "blocks.category.content"
	// LandingLabel is the landing page type's Label: its tab, column and
	// type option in the pages list.
	LandingLabel = "page_types.landing"
	// ShopLabel and ShopCurrency are the shop settings group's title (its
	// page and nav entry) and a field label.
	ShopLabel    = "shop.settings.label"
	ShopCurrency = "shop.settings.currency"
)

// EN is the demo's English.
var EN = cms.Lang{
	FaqLabel:        "FAQ",
	FaqDescription:  "A list of questions and answers; publishes a FAQPage schema.org node.",
	FaqHeading:      "Heading",
	FaqQuestions:    "Questions",
	FaqQuestion:     "Question",
	FaqAnswer:       "Answer",
	CategoryContent: "content",
	LandingLabel:    "Landing",
	ShopLabel:       "Shop",
	ShopCurrency:    "Currency",
}

// UK is the demo's Ukrainian.
var UK = cms.Lang{
	FaqLabel:        "Питання та відповіді",
	FaqDescription:  "Список питань і відповідей; публікує вузол schema.org FAQPage.",
	FaqHeading:      "Заголовок",
	FaqQuestions:    "Питання",
	FaqQuestion:     "Питання",
	FaqAnswer:       "Відповідь",
	CategoryContent: "Вміст",
	LandingLabel:    "Лендінг",
	ShopLabel:       "Магазин",
	ShopCurrency:    "Валюта",
}
