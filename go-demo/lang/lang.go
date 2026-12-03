// Package lang is the demo's own strings: a key per text, one dictionary per
// language, given to the cms as cms.Config.Lang. The FAQ block writes keys
// where its texts go; the admin shows them in the editor's language.
package lang

import "github.com/DiVotek/tbtop-cms/go/cms"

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
}
