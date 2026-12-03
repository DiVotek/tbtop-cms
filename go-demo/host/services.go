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

// ServiceFields are a service page's page.fields.
type ServiceFields struct {
	Price  *string       `json:"price"`
	Topics []cms.PageRef `json:"topics"`
	// Order is the order form the service template renders at the end.
	Order cms.FormProps `json:"order"`
}

// ResolveFields are the service's own fields plus the props of its order
// form (cms.NamedForm ServiceOrder), which no editor places.
func (Service) ResolveFields(rc *cms.ResolveContext, in cms.Input) (ServiceFields, error) {
	resolved := rc.ResolveFields(Service{}.Fields(rc.S()), in)
	out := ServiceFields{Topics: []cms.PageRef{}}
	if price, ok := resolved["price"].(string); ok {
		out.Price = &price
	}
	if topics, ok := resolved["topics"].([]cms.PageRef); ok {
		out.Topics = topics
	}
	order, err := rc.FormProps[ServiceOrder]()
	out.Order = order

	return out, err
}
