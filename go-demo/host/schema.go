package host

import (
	"github.com/DiVotek/tbtop-cms/go/cms"
)

// ServiceSchema publishes a service page as a schema.org Service: the page
// node with the site identity as provider and its price as an Offer (PHP: a
// SchemaType class in tbtop-cms.seo.schema_types).
type ServiceSchema struct {
	Currency string
}

func (ServiceSchema) Key() string   { return "Service" }
func (ServiceSchema) Label() string { return "Service" }

func (s ServiceSchema) Build(sc cms.SchemaContext) []any {
	node := sc.BaseNode("Service")
	if sc.Publisher != nil {
		node.Set("provider", sc.Publisher)
	}
	if price, ok := sc.Fields["price"].(string); ok && price != "" {
		node.Set("offers", cms.Obj("@type", "Offer", "price", price, "priceCurrency", s.Currency, "url", sc.URL))
	}

	return []any{node}
}
