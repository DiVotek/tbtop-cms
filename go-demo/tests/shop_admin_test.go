package tests

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/DiVotek/tbtop/packages/go/admin/admintest"
	"go.laravel.com/laraveltest"
)

const (
	gridID = "01JSHOPGRID0000000000000001"
	accID  = "01JSHOPACCS0000000000000001"
)

// shopEditor is page 1 with a product grid and an accessories block, both
// with a repeater whose row field is named products, open in the editor.
func shopEditor(t *testing.T) (*laraveltest.Client, *admintest.Page) {
	t.Helper()
	client := shopClient(t)
	setContent(t, client, 1,
		// 4 is archived, 99 deleted: both stored before.
		block(gridID, "productGrid", map[string]any{"rows": []any{
			map[string]any{"title": map[string]any{"en": "A"}, "products": []any{"1", "4"}},
			map[string]any{"title": map[string]any{"en": "B"}, "products": []any{"99"}},
		}}),
		block(accID, "accessories", map[string]any{"rows": []any{map[string]any{"category": "2", "products": []any{"3"}}}}),
	)
	client = client.ActingAs(adminUser(t, client, "admin@example.com"))
	page := admintest.New(t, client.Client, "/admin").Page("cms/pages/{page}/edit", admintest.Params{"page": 1}).AssertOK()

	return client, page
}

func optionLabels(t *testing.T, client *laraveltest.Client, url string, body map[string]any) []string {
	t.Helper()
	res := client.WithHeader("Accept", "application/json").PostJSON(url, body)
	if res.Status != 200 {
		t.Fatalf("%s: %d %s", url, res.Status, res.Body)
	}
	var out struct {
		Options []struct{ Label string } `json:"options"`
	}
	_ = json.Unmarshal([]byte(res.Body), &out)
	labels := []string{}
	for _, o := range out.Options {
		labels = append(labels, o.Label)
	}

	return labels
}

// Item 1: each repeater's products field answers with its own options.
func TestSameNamedRowFieldsOfTwoBlocksKeepTheirOwnOptions(t *testing.T) {
	client, page := shopEditor(t)
	grid := optionLabels(t, client, page.URL("selectOptions", "block_"+gridID+"_rows.products"), map[string]any{"search": ""})
	if !slices.Equal(grid, []string{"Case A", "Case B", "Phone A", "Phone B"}) {
		t.Errorf("grid options = %v, want the products on sale", grid)
	}
	acc := optionLabels(t, client, page.URL("selectOptions", "block_"+accID+"_rows.products"), map[string]any{"search": "", "deps": map[string]any{"category": "2"}})
	if !slices.Equal(acc, []string{"Case A", "Case B"}) {
		t.Errorf("accessories options = %v, want the category's", acc)
	}
	// the labels of the selected values come from the same field.
	if got := optionLabels(t, client, page.URL("selectOptions", "block_"+accID+"_rows.products"), map[string]any{"values": []any{"3"}, "deps": map[string]any{"category": "2"}}); !slices.Equal(got, []string{"Case A"}) {
		t.Errorf("selected labels = %v", got)
	}
}

// Item 2: an archived or deleted product the page stored still saves; a new
// id the query does not return is refused in the admin's language.
func TestStoredProductsSaveAndANewUnknownOneIsRefused(t *testing.T) {
	_, page := shopEditor(t)
	page.Form("pageEditor").Fill(admintest.Bag{
		"block_" + gridID + "_rows": []any{
			map[string]any{"title": map[string]any{"en": "A"}, "products": []any{"4", "1"}},
			map[string]any{"title": map[string]any{"en": "B"}, "products": []any{"99", "2"}},
		},
	}).Submit().AssertHasNoErrors()

	res := page.Form("pageEditor").Fill(admintest.Bag{
		"block_" + gridID + "_rows": []any{map[string]any{"title": map[string]any{"en": "A"}, "products": []any{"1", "77"}}},
	}).Submit()
	errs := res.Errors()["block_"+gridID+"_rows.0.products"]
	if len(errs) != 1 || !strings.Contains(errs[0], "Products") || !strings.Contains(errs[0], "invalid") {
		t.Fatalf("errors = %v", res.Errors())
	}
}
