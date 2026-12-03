// Package host is the golden host's own code: the FAQ block, the landing
// page type and its promo layout (PHP tests/Golden/Host, workbench FaqBlock).
package host

import (
	"strings"

	"github.com/DiVotek/tbtop/packages/go/admin"

	"github.com/DiVotek/tbtop-cms/go/cms"
)

// Landing is a page type in the promo layout.
type Landing struct{}

func (Landing) Key() string                  { return "landing" }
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

func (Faq) Kind() string     { return "faq" }
func (Faq) Label() string    { return "FAQ" }
func (Faq) Category() string { return "content" }
func (Faq) Description() string {
	return "A list of questions and answers; publishes a FAQPage schema.org node."
}

func (Faq) Form(s *admin.S) []admin.Node {
	return []admin.Node{
		s.Text("heading").Label("Heading").Translatable(),
		s.Repeater("items").Label("Questions").Fields(
			s.Text("question").Label("Question").Translatable(),
			s.Textarea("answer").Label("Answer").Translatable(),
		),
	}
}

func (Faq) Resolve(_ *cms.ResolveContext, in cms.Input) (any, error) {
	props := FaqProps{Heading: in.Text("heading"), Items: []FaqItem{}}
	items, _ := in["items"].([]any)
	for _, raw := range items {
		row, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		item := cms.Input(row)
		props.Items = append(props.Items, FaqItem{Question: item.Text("question"), Answer: item.Text("answer")})
	}

	return props, nil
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
func (Shop) Label() string       { return "Shop" }
func (Shop) Description() string { return "What the checkout shows." }
func (Shop) Fields(s *admin.S) []admin.Node {
	return []admin.Node{
		s.Text("currency").Label("Currency").Default("EUR").Required(),
		s.Text("banner").Label("Banner").Translatable(),
		s.Password("api_key").Label("Payment API key").Secret().Clearable(),
	}
}
