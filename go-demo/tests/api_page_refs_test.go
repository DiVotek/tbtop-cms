package tests

import (
	"testing"

	"github.com/DiVotek/tbtop/packages/go/admin"
	"go.laravel.com/db"

	"github.com/DiVotek/tbtop-cms/go/cms"
)

// profile is an article subtype whose fields the API once refused: a link
// and a collection pick (field types it has no kind for), next to a pages
// field limited to one type.
type profile struct{}

func (profile) Key() string   { return "profile" }
func (profile) Label() string { return "Profile" }
func (profile) Base() string  { return "article" }
func (profile) Fields(s *admin.S) []admin.Node {
	return []admin.Node{
		cms.Field[cms.Link](s, "site").Label("Site"),
		cms.CollectionPick(s, "reviews", "reviews").Label("Reviews"),
		cms.PagesMax(cms.PagesOf(cms.Field[cms.Pages](s, "author"), "category"), 2).Label("Author"),
	}
}

// A pages field takes ids and {"external_id"} refs, stored as ids, and
// refuses a page that is missing, trashed, of a type the field does not
// offer, or past its max; a link and a collection pick, which the API has no
// kind for, are stored as sent.
func TestThePagesAPIChecksPageRefsAndTakesOtherFieldsAsJSON(t *testing.T) {
	client := newClientOn(t, "storage/testing.sqlite", func(c *cms.Config) { c.PageTypes = append(c.PageTypes, profile{}) })
	seedScenario(t, client, "blog")
	exec(t, client, func() error {
		_, err := db.Table("tbtop_pages").WhereEq("id", 11).Update(client.Context(), db.Values{"subtype": "profile"})
		if err == nil {
			_, err = db.Table("tbtop_pages").WhereEq("id", 10).Update(client.Context(), db.Values{"external_id": "news"})
		}

		return err
	})
	as := client.WithToken(issue(t, client, "ed@example.test", ""))
	patch := func(fields map[string]any, want int) map[string]any {
		t.Helper()

		return status(t, as.PatchJSON(api+"/pages/11", map[string]any{"fields": fields}), want)
	}
	stored := func() map[string]any {
		t.Helper()

		return column(t, client, "tbtop_pages", "fields", "id", 11).(map[string]any)
	}

	link := map[string]any{"type": "url", "value": "https://example.com"}
	patch(map[string]any{"author": []any{map[string]any{"external_id": "news"}}, "site": link, "reviews": []any{"r1"}}, 200)
	fields := stored()
	if got := asJSON(fields["author"]); got != "[10]" {
		t.Errorf("author = %s, want [10]", got)
	}
	if asJSON(fields["site"]) != asJSON(link) || asJSON(fields["reviews"]) != `["r1"]` {
		t.Errorf("site/reviews = %v / %v, want as sent", fields["site"], fields["reviews"])
	}
	patch(map[string]any{"author": []any{"10"}}, 200)

	for name, c := range map[string]struct {
		value any
		key   string
		msg   string
	}{
		"not a ref":      {[]any{"nope"}, "fields.author.0", "The fields.author.0 field must be a page id or {\"external_id\": …}."},
		"missing id":     {[]any{99999}, "fields.author.0", "The selected fields.author.0 is invalid."},
		"unknown ext id": {[]any{map[string]any{"external_id": "gone"}}, "fields.author.0", "The selected fields.author.0 is invalid."},
		"wrong type":     {[]any{12}, "fields.author.0", "Page 12 is not of a type this field offers (category)."},
		"over the max":   {[]any{10, 10, 10}, "fields.author", "The fields.author field must not have more than 2 items."},
		"not a list":     {"10", "fields.author", "The fields.author field must be an array."},
	} {
		t.Run(name, func(t *testing.T) {
			errs := patch(map[string]any{"author": c.value}, 422)["errors"].(map[string]any)
			if list, _ := errs[c.key].([]any); len(list) == 0 || list[0] != c.msg {
				t.Errorf("errors = %v, want %s: %q", errs, c.key, c.msg)
			}
		})
	}
	exec(t, client, func() error {
		_, err := db.Table("tbtop_pages").WhereEq("id", 10).Update(client.Context(), db.Values{"deleted_at": "2026-01-01 00:00:00"})

		return err
	})
	errs := patch(map[string]any{"author": []any{10}}, 422)["errors"].(map[string]any)
	if list, _ := errs["fields.author.0"].([]any); len(list) == 0 || list[0] != "The selected fields.author.0 is invalid." {
		t.Errorf("a trashed page: %v", errs)
	}
}
