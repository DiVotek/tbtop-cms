package host

import "github.com/DiVotek/tbtop/packages/go/admin"

// Service is an article subtype: a service with a price, published as a
// schema.org Service.
type Service struct{}

func (Service) Key() string           { return "service" }
func (Service) Label() string         { return "Service" }
func (Service) Base() string          { return "article" }
func (Service) SchemaTypes() []string { return []string{"Service"} }
func (Service) Fields(s *admin.S) []admin.Node {
	return []admin.Node{s.Text("price").Label("Price").Required()}
}

// Services is a category subtype whose new articles are services.
type Services struct{}

func (Services) Key() string                  { return "services" }
func (Services) Label() string                { return "Services" }
func (Services) Base() string                 { return "category" }
func (Services) ChildSubtype() string         { return "service" }
func (Services) Fields(*admin.S) []admin.Node { return nil }
