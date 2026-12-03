package host

import (
	"context"
	"strconv"
	"sync/atomic"

	"github.com/DiVotek/tbtop/packages/go/admin"
	"go.laravel.com/model"

	"github.com/DiVotek/tbtop-cms/go/cms"

	"demo/models"
)

/* The demo shop: products in categories. Its blocks read products through
cms sources, so a page with many product fields reads each table once. */

// ProductQueries counts the products fetches, for the tests.
var ProductQueries atomic.Int64

// Products are the shop's products by id.
var Products = cms.NewSource(func(ctx context.Context, ids []int64) (map[int64]models.Product, error) {
	ProductQueries.Add(1)
	rows, err := model.Query[models.Product]().WhereIn("id", ids).Get(ctx)
	out := make(map[int64]models.Product, len(rows))
	for _, p := range rows {
		out[p.ID] = p
	}

	return out, err
})

// Categories are the shop's categories by id.
var Categories = cms.NewSource(func(ctx context.Context, ids []int64) (map[int64]models.Category, error) {
	rows, err := model.Query[models.Category]().WhereIn("id", ids).Get(ctx)
	out := make(map[int64]models.Category, len(rows))
	for _, c := range rows {
		out[c.ID] = c
	}

	return out, err
})

// ProductCard is a product as the site shows it.
type ProductCard struct {
	ID       int64   `json:"id"`
	Name     string  `json:"name"`
	Category *string `json:"category"`
	Archived bool    `json:"archived"`
}

// ProductPick is a field type: a pick of products, resolved to cards.
type ProductPick struct{}

func (ProductPick) Kind() string  { return "products" }
func (ProductPick) Label() string { return "Products" }

func (ProductPick) Field(s *admin.S, name string) *admin.SelectField {
	return s.Select(name).Multiple().From(model.Query[models.Product](), "name")
}

func (ProductPick) Resolve(rc *cms.ResolveContext, v cms.Value, _ admin.Field) ([]ProductCard, error) {
	var picked []string
	if err := v.Bind(&picked); err != nil {
		return nil, err
	}

	return productCards(rc, ids(picked))
}

// productCards are the products of ids that exist, in order, with their
// categories (the next wave).
func productCards(rc *cms.ResolveContext, ids []int64) ([]ProductCard, error) {
	found, err := rc.LoadMany(Products, ids)
	if err != nil {
		return nil, err
	}
	var categoryIDs []int64
	for _, p := range found {
		categoryIDs = append(categoryIDs, p.CategoryID)
	}
	categories, err := rc.LoadMany(Categories, categoryIDs)
	if err != nil {
		return nil, err
	}
	cards := []ProductCard{}
	for _, id := range ids {
		p, ok := found[id]
		if !ok {
			continue
		}
		card := ProductCard{ID: p.ID, Name: p.Name, Archived: p.Archived}
		if c, ok := categories[p.CategoryID]; ok {
			card.Category = &c.Name
		}
		cards = append(cards, card)
	}

	return cards, nil
}

func ids(raw []string) []int64 {
	var out []int64
	for _, s := range raw {
		if id, err := strconv.ParseInt(s, 10, 64); err == nil && id > 0 {
			out = append(out, id)
		}
	}

	return out
}

// ProductGrid lists products in rows; its props are its fields (no Resolve).
type ProductGrid struct{}

func (ProductGrid) Kind() string        { return "productGrid" }
func (ProductGrid) Category() string    { return "Shop" }
func (ProductGrid) Description() string { return "Rows of picked products, each with its category." }
func (ProductGrid) Category() string    { return "shop" }
func (ProductGrid) Description() string { return "Rows of products with a title each." }
func (ProductGrid) Form(s *admin.S) []admin.Node {
	return []admin.Node{
		s.Text("heading").Label("Heading").Translatable(),
		s.Repeater("rows").Label("Rows").Fields(
			s.Text("title").Label("Title").Translatable(),
			cms.Field[ProductPick](s, "products").Label("Products").Required(),
		),
	}
}

// Accessories lists the accessories of a category per row: a row's products
// come from another query than ProductGrid's same-named field.
type Accessories struct{}

func (Accessories) Kind() string        { return "accessories" }
func (Accessories) Category() string    { return "Shop" }
func (Accessories) Description() string { return "Products picked per category." }
func (Accessories) Category() string    { return "shop" }
func (Accessories) Form(s *admin.S) []admin.Node {
	return []admin.Node{
		s.Repeater("rows").Label("Rows").Fields(
			s.Select("category").Label("Category").From(model.Query[models.Category](), "name"),
			s.Select("products").Label("Accessories").Multiple().DependsOn("category").
				FromUsing(func(_ *admin.Ctx, deps map[string]string) *model.Builder[models.Product] {
					return model.Query[models.Product]().WhereEq("category_id", deps["category"])
				}, "name"),
		),
	}
}

// Spotlight features one product; without one the block is left out.
type Spotlight struct{}

// SpotlightFields are Spotlight's stored values.
type SpotlightFields struct {
	Heading string `json:"heading"`
	Product string `json:"product"`
}

// SpotlightProps are Spotlight's props.
type SpotlightProps struct {
	Heading string      `json:"heading"`
	Product ProductCard `json:"product"`
}

func (Spotlight) Kind() string        { return "productSpotlight" }
func (Spotlight) Category() string    { return "Shop" }
func (Spotlight) Description() string { return "One product, hidden when it is gone." }
func (Spotlight) Category() string    { return "shop" }
func (Spotlight) Form(s *admin.S) []admin.Node {
	return []admin.Node{
		s.Text("heading").Label("Heading").Translatable(),
		s.Select("product").Label("Product").From(model.Query[models.Product](), "name"),
	}
}

func (Spotlight) Resolve(rc *cms.ResolveContext, in SpotlightFields) (*SpotlightProps, error) {
	cards, err := productCards(rc, ids([]string{in.Product}))
	if err != nil || len(cards) == 0 {
		return nil, err
	}

	return &SpotlightProps{Heading: in.Heading, Product: cards[0]}, nil
}
