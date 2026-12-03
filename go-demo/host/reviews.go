package host

import (
	"github.com/DiVotek/tbtop/packages/go/admin"

	"github.com/DiVotek/tbtop-cms/go/cms"
)

// Reviews are customer quotes, each related to the pages it speaks about.
type Reviews struct{}

func (Reviews) Key() string           { return "reviews" }
func (Reviews) Label() string         { return "Reviews" }
func (Reviews) SingularLabel() string { return "review" }
func (Reviews) Fields(s *admin.S) []admin.Node {
	return []admin.Node{
		s.Text("author").Label("Author").Required(),
		s.Textarea("quote").Label("Quote").Translatable(),
		cms.Field[cms.Pages](s, "services").Label("Services"),
	}
}

// Testimonials shows reviews: the editor picks which per block.
type Testimonials struct{}

func (Testimonials) Kind() string  { return "testimonials" }
func (Testimonials) Label() string { return "Testimonials" }
func (Testimonials) Form(s *admin.S) []admin.Node {
	return []admin.Node{
		s.Text("heading").Label("Heading").Translatable(),
		cms.CollectionPick(s, "reviews", "reviews").Max(6).Label("Reviews"),
	}
}
