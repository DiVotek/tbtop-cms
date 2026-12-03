package tests

import (
	"crypto/sha256"
	"encoding/hex"
	"testing"

	"go.laravel.com/db"
	"go.laravel.com/laraveltest"
)

func exec(t *testing.T, client *laraveltest.Client, run func() error) {
	t.Helper()
	if err := run(); err != nil {
		t.Fatal(err)
	}
}

// A token of another model (a customer's) with the id of an admin is not
// that admin, as Sanctum checks the tokenable is the provider's model.
func TestATokenOfAnotherModelDoesNotActAsTheUserWithItsID(t *testing.T) {
	client := blogClient(t)
	sum := sha256.Sum256([]byte("customer-token"))
	exec(t, client, func() error {
		return db.Table("personal_access_tokens").Insert(client.Context(), db.Values{
			"id": 99, "tokenable_type": `App\Models\Customer`, "tokenable_id": 1, "name": "shop",
			"token": hex.EncodeToString(sum[:]), "abilities": `["*","pages:page:1"]`,
			"created_at": "2026-01-15 10:00:00", "updated_at": "2026-01-15 10:00:00",
		})
	})
	status(t, client.WithToken("99|customer-token").GetJSON(api+"/token"), 401)
}

// The 404 log lists the latest seen first and redirects the last made
// first, as PHP orders them.
func TestTheNotFoundLogAndRedirectsListInPHPsOrder(t *testing.T) {
	client := blogClient(t)
	for _, hit := range []struct {
		path string
		hits int
		at   string
	}{{"often-but-old", 50, "2026-01-01 09:00:00"}, {"rare-but-recent", 1, "2026-01-14 09:00:00"}} {
		exec(t, client, func() error {
			return db.Table("tbtop_not_found_hits").Insert(client.Context(), db.Values{
				"locale": "en", "path": hit.path, "path_hash": hit.path, "hits": hit.hits,
				"first_seen_at": hit.at, "last_seen_at": hit.at, "is_ignored": false, "created_at": hit.at, "updated_at": hit.at,
			})
		})
	}
	// Made after the seeded redirect, though stamped earlier (an import).
	exec(t, client, func() error {
		return db.Table("tbtop_redirects").Insert(client.Context(), db.Values{
			"id": 2, "locale": "en", "from_path": "imported", "to_path": "blog", "status_code": 301, "is_auto": false,
			"created_at": "2025-06-01 10:00:00", "updated_at": "2025-06-01 10:00:00",
		})
	})
	as := client.WithToken(issue(t, client, "seo@example.test", "--site=notfound:read,redirects:read"))

	hits := status(t, as.GetJSON(api+"/not-found"), 200)["data"].([]any)
	if first := hits[0].(map[string]any)["path"]; first != "rare-but-recent" {
		t.Errorf("first hit = %v, want the latest seen", first)
	}
	redirects := status(t, as.GetJSON(api+"/redirects"), 200)["data"].([]any)
	if first := redirects[0].(map[string]any)["id"]; first != float64(2) {
		t.Errorf("first redirect = %v, want the last made (2)", first)
	}
}

// An error page is found by its key, never by a path: an API write gives it
// no slug.
func TestAnAPIWriteGivesAnErrorPageNoSlug(t *testing.T) {
	client := blogClient(t)
	exec(t, client, func() error {
		return db.Table("tbtop_pages").Insert(client.Context(), db.Values{
			"id": 50, "type": "page", "status": "published", "is_system": true, "system_key": "error_404",
			"name": `{"en":"Not found","uk":"Не знайдено"}`, "content": "[]", "is_indexable": true, "sort_order": 0,
			"lock_version": 0, "published_at": "2026-01-10 09:00:00", "created_at": "2026-01-15 10:00:00", "updated_at": "2026-01-15 10:00:00",
		})
	})
	as := client.WithToken(issue(t, client, "seo@example.test", "--pages=50 --actions=read,update"))

	status(t, as.PatchJSON(api+"/pages/50", map[string]any{"translations": map[string]any{"en": map[string]any{"heading": "Lost?"}}}), 200)
	if n, err := db.Table("tbtop_page_slugs").WhereEq("page_id", 50).Count(client.Context()); err != nil || n != 0 {
		t.Errorf("the error page has %d slugs (%v), want none", n, err)
	}
}

// A child that moves with its parent and has no row in a locale takes its
// slug from its name in the default locale, not page-{id}.
func TestAMovedChildFallsBackToItsDefaultLocaleName(t *testing.T) {
	client := blogClient(t)
	exec(t, client, func() error {
		_, err := db.Table("tbtop_page_slugs").WhereEq("page_id", 14).WhereEq("locale", "uk").Delete(client.Context())

		return err
	})
	as := client.WithToken(issue(t, client, "editor@example.test", "--pages=10 --actions=read,update"))

	status(t, as.PatchJSON(api+"/pages/10", map[string]any{"translations": map[string]any{"uk": map[string]any{"slug": "blogg"}}}), 200)
	if path := column(t, client, "tbtop_page_slugs", "path", "page_id", 14, "locale", "uk"); path != "blogg/future-post" {
		t.Errorf("uk path = %v, want blogg/future-post", path)
	}
}

// A page missing a name in a shown locale is refused for that alone, before
// its schedule is judged, as PHP throws on the names first.
func TestPublishingWithoutANameReportsOnlyTheName(t *testing.T) {
	client := blogClient(t)
	exec(t, client, func() error {
		_, err := db.Table("tbtop_pages").WhereEq("id", 13).Update(client.Context(), db.Values{
			"name": `{"en":"Draft post"}`, "unpublish_at": "2020-01-01 00:00:00",
		})

		return err
	})
	got := status(t, client.WithToken(goldenToken).PostJSON(api+"/pages/13/publish", nil), 422)
	errs := got["errors"].(map[string]any)
	if _, ok := errs["translations.uk.name"]; !ok || len(errs) != 1 {
		t.Errorf("errors = %v, want only translations.uk.name", errs)
	}
}

// cms:api-token refuses pages that do not exist, a system page as a tree
// and unknown types; a site-only token stores no pages abilities.
func TestTheTokenCommandChecksWhatItNames(t *testing.T) {
	client := blogClient(t)
	adminUser(t, client, "editor@example.test")
	client.Command("cms:api-token editor@example.test --pages=999").
		AssertFailed().AssertErrorOutputContains("These ids in --pages are not valid pages: 999.")
	client.Command("cms:api-token editor@example.test --trees=1").
		AssertFailed().AssertErrorOutputContains("These ids in --trees are not valid pages: 1.")
	client.Command("cms:api-token editor@example.test --parents=10 --types=nope").
		AssertFailed().AssertErrorOutputContains("Unknown value in --types: nope.")

	as := client.WithToken(issue(t, client, "seo@example.test", "--site=redirects:read"))
	if got := status(t, as.GetJSON(api+"/token"), 200); asJSON(got["types"]) != "[]" {
		t.Errorf("a site-only token's types = %v, want none", got["types"])
	}
}
