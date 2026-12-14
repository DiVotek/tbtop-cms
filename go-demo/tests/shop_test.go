package tests

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"go.laravel.com/db"
	"go.laravel.com/laraveltest"

	"demo/host"
)

// shopClient is the landing fixture plus a shop: Phones (1) and Cases (2),
// products 1-5, product 4 archived.
func shopClient(t *testing.T) *laraveltest.Client {
	t.Helper()
	var input goldenInput
	readJSON(t, fixtures+"/landing/input.json", &input)
	client := newClient(t)
	seed(t, client, input)
	ctx := client.Context()
	at := "2026-12-03 00:00:00"
	for id, name := range []string{"Phones", "Cases"} {
		exec(t, client, func() error {
			return db.Table("categories").Insert(ctx, db.Values{"id": id + 1, "name": name, "created_at": at, "updated_at": at})
		})
	}
	for id, p := range []struct {
		name     string
		category int
	}{{"Phone A", 1}, {"Phone B", 1}, {"Case A", 2}, {"Old phone", 1}, {"Case B", 2}} {
		exec(t, client, func() error {
			return db.Table("products").Insert(ctx, db.Values{
				"id": id + 1, "name": p.name, "category_id": p.category, "archived": id == 3, "created_at": at, "updated_at": at,
			})
		})
	}

	return client
}

func setContent(t *testing.T, client *laraveltest.Client, page int, blocks ...map[string]any) {
	t.Helper()
	raw, _ := json.Marshal(blocks)
	exec(t, client, func() error {
		_, err := db.Table("tbtop_pages").WhereEq("id", page).Update(client.Context(), db.Values{"content": string(raw)})

		return err
	})
}

func block(id, kind string, data map[string]any) map[string]any {
	return map[string]any{"id": id, "kind": kind, "active": true, "data": data}
}

// Three blocks and a repeater of ten rows of products read the products
// table once, each id once; the products' categories go in one more query.
func TestAPageReadsItsProductsInOneQuery(t *testing.T) {
	client := shopClient(t)
	var rows []any
	for i := range 10 {
		rows = append(rows, map[string]any{"title": fmt.Sprint("Row ", i), "products": []any{fmt.Sprint(i%5 + 1), "1"}})
	}
	setContent(t, client, 1,
		block("01JSHOPGRID0000000000000001", "productGrid", map[string]any{"heading": "Shop", "rows": rows}),
		block("01JSHOPSPOT0000000000000001", "productSpotlight", map[string]any{"heading": "Pick", "product": "1"}),
		block("01JSHOPGRID0000000000000002", "productGrid", map[string]any{"rows": []any{map[string]any{"products": []any{"2", "99"}}}}),
		block("01JSHOPSPOT0000000000000002", "productSpotlight", map[string]any{"product": "99"}),
	)
	host.ProductQueries.Store(0)
	body := client.WithHeader("X-Inertia", "true").Get("/about-us").AssertOK().Body
	if n := host.ProductQueries.Load(); n != 1 {
		t.Errorf("products were read in %d queries, want 1", n)
	}
	for _, want := range []string{
		`{"archived":true,"category":"Phones","id":4,"name":"Old phone"}`,
		`"heading":"Pick","product":{"archived":false,"category":"Phones","id":1,"name":"Phone A"}`,
		`"rows":[{"products":[{"archived":false,"category":"Phones","id":2,"name":"Phone B"}],"title":null}]`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("the page lacks %s:\n%s", want, body[strings.Index(body, `"page"`):])
		}
	}
	// a spotlight on a deleted product is left out.
	if strings.Contains(body, "01JSHOPSPOT0000000000000002") {
		t.Errorf("the empty spotlight is on the page")
	}
}

// The generated props types are up to date with the demo's blocks.
func TestTheBlockPropsTypesAreUpToDate(t *testing.T) {
	client := newClient(t)
	client.Command("cms:blocks:types --check --path=../resources/js/cms/blocks.generated.ts").AssertSuccessful()
	client.Command("cms:blocks:types --check --path=../resources/js/cms/missing.generated.ts").AssertFailed().
		AssertErrorOutputContains("missing.generated.ts does not exist. Run `cms:blocks:types` to generate it.")
}
