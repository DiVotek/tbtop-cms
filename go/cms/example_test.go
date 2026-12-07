package cms_test

import (
	"context"
	"fmt"

	"github.com/DiVotek/tbtop/packages/go/admin"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"

	"github.com/DiVotek/tbtop-cms/go/cms"
	"github.com/DiVotek/tbtop-cms/go/cms/blocks"
)

// Faq is a block whose props are its form's values, each resolved by its kind.
type Faq struct{}

func (Faq) Kind() string { return "Faq" }

func (Faq) Form(s *admin.S) []admin.Node {
	return []admin.Node{
		s.Text("heading").Label("Heading").Translatable(),
		s.Repeater("items").Label("Questions").Fields(
			s.Text("question").Label("Question").Translatable().Required(),
			s.Textarea("answer").Label("Answer").Translatable(),
		),
	}
}

// Product is a host record a block shows.
type Product struct {
	ID    int64  `json:"id"`
	Title string `json:"title"`
}

// products reads products for every block of a page in one query: the
// blocks resolve concurrently, and Load batches the keys they ask for.
var products = cms.NewSource(func(ctx context.Context, ids []int64) (map[int64]Product, error) {
	// model.Query[Product]().WhereIn("id", ids).Get(ctx), keyed by ID.
	out := map[int64]Product{}
	for _, id := range ids {
		out[id] = Product{ID: id, Title: fmt.Sprint("Product ", id)}
	}

	return out, nil
})

// Spotlight stores a product id and renders the product: its Resolve turns
// the stored fields into the props the React component gets.
type Spotlight struct{}

// SpotlightFields are the stored values, by the form's field names.
type SpotlightFields struct {
	Heading string `json:"heading"`
	Product int64  `json:"product"`
}

// SpotlightProps are what the site renders.
type SpotlightProps struct {
	Heading string   `json:"heading"`
	Product *Product `json:"product"`
}

func (Spotlight) Kind() string { return "Spotlight" }

func (Spotlight) Form(s *admin.S) []admin.Node {
	return []admin.Node{
		s.Text("heading").Label("Heading").Translatable(),
		s.Number("product").Label("Product id").Required(),
	}
}

// Resolve is found by reflection when the cms starts; a wrong signature, or
// a json tag that names no field of the form, fails the start.
func (Spotlight) Resolve(rc *cms.ResolveContext, in SpotlightFields) (SpotlightProps, error) {
	product, ok, err := rc.Load(products, in.Product)
	if err != nil || !ok {
		return SpotlightProps{Heading: in.Heading}, err
	}

	return SpotlightProps{Heading: in.Heading, Product: &product}, nil
}

// Newsletter is a form block: the cms validates a submit into
// NewsletterRequest and, with no Handle method, stores it in the inbox.
type Newsletter struct {
	cms.Accepts[NewsletterRequest]
}

// NewsletterRequest is a laravel-go form request.
type NewsletterRequest struct {
	Email string `json:"email"`
}

func (r *NewsletterRequest) Rules() validation.Rules {
	return validation.For(r, rule.Field(&r.Email, rule.Required, rule.Email))
}

func (Newsletter) Kind() string { return "Newsletter" }

func (Newsletter) Form(s *admin.S) []admin.Node {
	return []admin.Node{s.Text("heading").Label("Heading").Translatable()}
}

// Landing is a page type with fields of its own, resolved into page.fields.
type Landing struct{}

func (Landing) Key() string { return "landing" }

func (Landing) Fields(s *admin.S) []admin.Node {
	return []admin.Node{s.Text("campaign").Label("Campaign")}
}

// A host lists everything its site has in one Config. The returned *CMS goes
// into laravel.Options.Packages and onto the admin panel's Packages.
func Example() {
	site := cms.New(cms.Config{
		Blocks:      []cms.Block{blocks.Hero{}, blocks.ContactForm{}, Faq{}, Spotlight{}, Newsletter{}},
		PageTypes:   append(cms.DefaultPageTypes(), Landing{}),
		SchemaTypes: cms.DefaultSchemaTypes(),
	})

	fmt.Println(site.BlockKinds())
	fmt.Println(site.PageTypeKeys())
	// Output:
	// [Hero ContactForm Faq Spotlight Newsletter]
	// [page category article landing]
}
