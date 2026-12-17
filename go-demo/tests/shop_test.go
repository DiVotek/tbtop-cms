package tests

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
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

// The registry comes from the components folder --components names; a block
// without a component there is left out with a warning, not a failure.
func TestTheRegistryReadsTheComponentsFolderItIsGiven(t *testing.T) {
	dir := t.TempDir()
	components := filepath.Join(dir, "blocks")
	if err := os.MkdirAll(components, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(components, "Hero.tsx"), []byte("export const Hero = () => null;\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	client := newClient(t)
	result := client.Command("cms:blocks:types --path=" + filepath.Join(dir, "cms", "blocks.generated.ts") + " --components=" + components).AssertSuccessful()
	result.AssertErrorOutputContains("Block [faq] has no component")

	registry, err := os.ReadFile(filepath.Join(dir, "cms", "registry.generated.ts"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(registry), `import { Hero } from "../blocks/Hero";`) {
		t.Fatalf("the registry does not import Hero from the components folder:\n%s", registry)
	}
	if strings.Contains(string(registry), "faq") {
		t.Fatalf("the registry lists a block without a component:\n%s", registry)
	}

	client.Command("cms:blocks:types --path=" + filepath.Join(dir, "cms", "blocks.generated.ts") + " --components=" + filepath.Join(dir, "missing")).
		AssertFailed().AssertErrorOutputContains("does not exist")
}
