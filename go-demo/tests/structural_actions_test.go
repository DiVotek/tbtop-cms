package tests

import (
	"cmp"
	"math"
	"slices"
	"testing"

	"github.com/DiVotek/tbtop/packages/go/admin/admintest"
	"go.laravel.com/db"
)

// A block action saves the form outside Save, as PHP's PageEditBlockTabs: it
// never publishes or unpublishes (the stored status stays), and on a draft
// the form's rules do not block it, while a published page runs them first.
func TestABlockActionKeepsTheStatusAndGatesOnlyAPublishedPage(t *testing.T) {
	client, panel := landingAdmin(t)
	edit := func() *admintest.Page { return panel.Page("cms/pages/{page}/edit", admintest.Params{"page": 1}) }
	blank := admintest.Bag{"name": map[string]any{"en": "", "uk": ""}}

	edit().Form("pageEditor").Fill(blank).CallAction("addBlock_faq").AssertHasErrors("name.en")
	edit().Form("pageEditor").Fill(admintest.Bag{"block_" + hero + "_ctaHref": "javascript:alert(1)"}).
		CallAction("addBlock_faq").AssertHasErrors("block_" + hero + "_ctaHref")

	if _, err := db.Table("tbtop_pages").WhereEq("id", 1).Update(client.Context(), db.Values{"status": "draft"}); err != nil {
		t.Fatal(err)
	}
	edit().Form("pageEditor").Fill(admintest.Bag{"status": "published"}).Fill(blank).
		CallAction("addBlock_faq").AssertHasNoErrors().AssertNotified("Block added.")
	if status := column(t, client, "tbtop_pages", "status", "id", 1); status != "draft" {
		t.Errorf("a block action published the draft: status = %v", status)
	}
	content := column(t, client, "tbtop_pages", "content", "id", 1).([]any)
	if len(content) != 5 {
		t.Errorf("the block must be added: %v", content)
	}
}

// Move up and down trade a block's place with its neighbour and number the
// blocks 0, 1, 2…; the first block has no move up, the last no move down.
func TestABlockMovesUpAndDown(t *testing.T) {
	client, panel := landingAdmin(t)
	edit := func() *admintest.Page { return panel.Page("cms/pages/{page}/edit", admintest.Params{"page": 1}) }
	order := func() []string {
		rows := column(t, client, "tbtop_pages", "content", "id", 1).([]any)
		// A row without a sort comes last, as the editor shows it.
		sortOf := func(row any) float64 {
			if n, ok := row.(map[string]any)["sort"].(float64); ok {
				return n
			}

			return math.MaxFloat64
		}
		slices.SortStableFunc(rows, func(a, b any) int { return cmp.Compare(sortOf(a), sortOf(b)) })
		var ids []string
		for _, raw := range rows {
			ids = append(ids, raw.(map[string]any)["id"].(string))
		}

		return ids
	}
	before := order()
	if before[0] != hero {
		t.Fatalf("the hero is not first: %v", before)
	}
	edit().AssertActionHidden("moveBlockUp_" + hero).AssertActionHidden("moveBlockDown_" + before[len(before)-1])

	edit().Form("pageEditor").CallAction("moveBlockDown_" + hero).AssertHasNoErrors().AssertNotified("Block moved")
	want := append([]string{before[1], hero}, before[2:]...)
	if got := order(); !slices.Equal(got, want) {
		t.Errorf("after move down = %v, want %v", got, want)
	}
	edit().Form("pageEditor").CallAction("moveBlockUp_" + hero).AssertHasNoErrors()
	if got := order(); !slices.Equal(got, before) {
		t.Errorf("after move up = %v, want %v", got, before)
	}
	rows := column(t, client, "tbtop_pages", "content", "id", 1).([]any)
	for _, raw := range rows {
		row := raw.(map[string]any)
		if want := float64(slices.Index(before, row["id"].(string))); row["sort"] != want {
			t.Errorf("block %v sort = %v, want %v", row["id"], row["sort"], want)
		}
	}
}
