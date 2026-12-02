// Package blocks holds the stock blocks a host may register: Hero and
// ContactForm. Ports of PHP HeroBlock and ContactForm.
package blocks

import (
	"strings"

	"github.com/DiVotek/tbtop/packages/go/admin"

	"github.com/DiVotek/tbtop-cms/go/cms"
)

// Hero is a full-width intro section: a headline, an optional subtitle and
// image, and a call-to-action button. Register it as cms.WithResolve(blocks.Hero{}).
type Hero struct{}

// HeroProps are Hero's props.
type HeroProps struct {
	Title    string  `json:"title"`
	Subtitle *string `json:"subtitle"`
	Image    *string `json:"image"`
	Cta      *Cta    `json:"cta"`
}

// Cta is a call-to-action button.
type Cta struct {
	Label string `json:"label"`
	Href  string `json:"href"`
}

func (Hero) Kind() string     { return "Hero" }
func (Hero) Label() string    { return "Hero" }
func (Hero) Category() string { return "content" }
func (Hero) Description() string {
	return "Full-width intro section: a headline, optional subtitle, image, and a call-to-action button."
}

func (Hero) Form(s *admin.S) []admin.Node {
	return []admin.Node{
		s.Text("title").Label("Title").Translatable().Required(),
		s.Textarea("subtitle").Label("Subtitle").Translatable(),
		s.Text("image").Label("Image URL"),
		s.Text("ctaLabel").Label("CTA label").Translatable(),
		s.Text("ctaHref").Label("CTA link").Rules(cms.SafeHrefRule),
	}
}

func (Hero) Resolve(_ *cms.ResolveContext, in cms.Input) (any, error) {
	props := HeroProps{
		Title:    in.Text("title"),
		Subtitle: clean(in["subtitle"]),
		Image:    clean(in["image"]),
	}
	label, href := clean(in["ctaLabel"]), clean(in["ctaHref"])
	if label != nil && href != nil && cms.SafeHref(*href) {
		props.Cta = &Cta{Label: *label, Href: *href}
	}

	return props, nil
}

func (Hero) Markdown(props cms.Props, mc *cms.MarkdownContext) (string, bool) {
	cta := ""
	if c := props.Map("cta"); c != nil {
		cta = mc.Link(cms.Props(c).String("label"), cms.Props(c).String("href"))
	}

	return join(mc.Heading(props.String("title"), 2), mc.Text(props.String("subtitle")), cta), true
}

// clean is a trimmed string; nil for a non-string or a blank one.
func clean(v any) *string {
	s, ok := v.(string)
	if !ok {
		return nil
	}
	s = strings.TrimSpace(s)
	if s == "" {
		return nil
	}

	return &s
}

// join joins the non-empty parts with a blank line.
func join(parts ...string) string {
	var out []string
	for _, p := range parts {
		if p != "" {
			out = append(out, p)
		}
	}

	return strings.Join(out, "\n\n")
}
