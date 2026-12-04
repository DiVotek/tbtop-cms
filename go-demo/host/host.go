// Package host is the golden host's own code: the FAQ block, the landing
// page type and its promo layout (PHP tests/Golden/Host, workbench FaqBlock).
package host

import (
	"strings"

	"github.com/DiVotek/tbtop/packages/go/admin"

	"github.com/DiVotek/tbtop-cms/go/cms"

	"demo/lang"
)

// Landing is a page type in the promo layout.
type Landing struct{}

func (Landing) Key() string                  { return "landing" }
func (Landing) Label() string                { return lang.LandingLabel }
func (Landing) Fields(*admin.S) []admin.Node { return nil }
func (Landing) Layout() string               { return "promo" }

// Promo is a layout with a tagline and a banner block list.
type Promo struct{}

func (Promo) Key() string   { return "promo" }
func (Promo) Label() string { return "Promo" }
func (Promo) Fields(s *admin.S) []admin.Node {
	return []admin.Node{
		s.Text("tagline").Translatable(),
		cms.Blocks("banner"),
	}
}

// PromoFields are the promo layout's stored values, in the page's locale.
type PromoFields struct {
	Tagline *string `json:"tagline"`
}

// PromoData is what the site gets as page.layout.data (cms:blocks:types
// types it, with the banner block list as a render spec).
type PromoData struct {
	// Tagline is null when the editor left it empty.
	Tagline *string `json:"tagline"`
}

func (Promo) ResolveData(_ *cms.ResolveContext, in PromoFields) (PromoData, error) {
	if in.Tagline != nil && strings.TrimSpace(*in.Tagline) == "" {
		in.Tagline = nil
	}

	return PromoData(in), nil
}

// Faq is a list of questions and answers; it publishes a FAQPage node.
type Faq struct{}

// FaqProps are Faq's props.
type FaqProps struct {
	Heading string    `json:"heading"`
	Items   []FaqItem `json:"items"`
}

// FaqItem is one question.
type FaqItem struct {
	Question string `json:"question"`
	Answer   string `json:"answer"`
}

func (Faq) Kind() string { return "faq" }

// Its texts are keys of the demo's dictionaries (lang.EN, lang.UK).
func (Faq) Label() string       { return lang.FaqLabel }
func (Faq) Category() string    { return lang.CategoryContent }
func (Faq) Description() string { return lang.FaqDescription }

func (Faq) Form(s *admin.S) []admin.Node {
	return []admin.Node{
		s.Text("heading").Label(lang.FaqHeading).Translatable(),
		s.Repeater("items").Label(lang.FaqQuestions).Fields(
			s.Text("question").Label(lang.FaqQuestion).Translatable(),
			s.Textarea("answer").Label(lang.FaqAnswer).Translatable(),
		),
	}
}

// FaqFields are Faq's stored values.
type FaqFields struct {
	Heading string    `json:"heading"`
	Items   []FaqItem `json:"items"`
}

func (Faq) Resolve(_ *cms.ResolveContext, in FaqFields) (FaqProps, error) {
	return FaqProps{Heading: in.Heading, Items: append([]FaqItem{}, in.Items...)}, nil
}

func (Faq) Schema(props cms.Props, sc cms.SchemaContext) any {
	var entities []any
	for _, raw := range orderedList(props["items"]) {
		item := cms.Props(asMap(raw))
		question := strings.TrimSpace(item.String("question"))
		if question == "" {
			continue
		}
		entities = append(entities, cms.Obj(
			"@type", "Question",
			"name", question,
			"acceptedAnswer", cms.Obj("@type", "Answer", "text", item.String("answer")),
		))
	}
	if len(entities) == 0 {
		return nil
	}

	return cms.Obj("@context", "https://schema.org", "@type", "FAQPage", "mainEntityOfPage", sc.URL, "mainEntity", entities)
}

func (Faq) Markdown(props cms.Props, mc *cms.MarkdownContext) (string, bool) {
	parts := []string{mc.Heading(props.String("heading"), 2)}
	for _, raw := range orderedList(props["items"]) {
		item := cms.Props(asMap(raw))
		if question := mc.Heading(item.String("question"), 3); question != "" {
			parts = append(parts, question+"\n\n"+mc.Text(item.String("answer")))
		}
	}
	var out []string
	for _, p := range parts {
		if p != "" {
			out = append(out, p)
		}
	}

	return strings.Join(out, "\n\n"), true
}

func orderedList(v any) []any {
	list, _ := v.([]any)

	return list
}

func asMap(v any) map[string]any {
	m, _ := v.(map[string]any)

	return m
}

// Shop is a host settings group: its own page under Settings.
type Shop struct{}

func (Shop) Key() string         { return "shop" }
func (Shop) Label() string       { return lang.ShopLabel }
func (Shop) Description() string { return "What the checkout shows." }
func (Shop) Fields(s *admin.S) []admin.Node {
	return []admin.Node{
		s.Text("currency").Label(lang.ShopCurrency).Default("EUR").Required(),
		s.Text("banner").Label("Banner").Translatable(),
		s.Password("api_key").Label("Payment API key").Secret().Clearable(),
	}
}
