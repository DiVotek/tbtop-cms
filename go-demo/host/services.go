package host

import (
	"github.com/DiVotek/tbtop/packages/go/admin"

	"github.com/DiVotek/tbtop-cms/go/cms"
)

// Service is an article subtype: a service with a price, published as a
// schema.org Service.
type Service struct{}

func (Service) Key() string           { return "service" }
func (Service) Label() string         { return "Service" }
func (Service) Base() string          { return "article" }
func (Service) SchemaTypes() []string { return []string{"Service"} }
func (Service) Fields(s *admin.S) []admin.Node {
	return []admin.Node{
		s.Text("price").Label("Price").Required(),
		cms.PagesOf(cms.Field[cms.Pages](s, "topics"), "category/topic").Label("Topics"),
	}
}

// Services is a category subtype whose new articles are services.
type Services struct{}

func (Services) Key() string                  { return "services" }
func (Services) Label() string                { return "Services" }
func (Services) Base() string                 { return "category" }
func (Services) ChildSubtype() string         { return "service" }
func (Services) Fields(*admin.S) []admin.Node { return nil }

// Topic is a category subtype a service is tagged with through its topics
// field: an archive, so a topic no live service picks is noindex and stays
// out of the sitemap.
type Topic struct{}

func (Topic) Key() string                  { return "topic" }
func (Topic) Label() string                { return "Topic" }
func (Topic) Base() string                 { return "category" }
func (Topic) ArchiveOf() string            { return "topics" }
func (Topic) Fields(*admin.S) []admin.Node { return nil }
