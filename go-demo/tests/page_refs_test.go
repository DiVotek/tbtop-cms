package tests

import (
	"strings"
	"testing"

	"github.com/DiVotek/tbtop/packages/go/admin/admintest"
	"go.laravel.com/db"
	"go.laravel.com/laraveltest"
)

// addTopic is a published topic (an archive of services' topics) at /seo.
func addTopic(t *testing.T, client *laraveltest.Client) {
	t.Helper()
	exec(t, client, func() error {
		if err := db.Table("tbtop_pages").Insert(client.Context(), db.Values{
			"id": 60, "type": "category", "subtype": "topic", "status": "published", "is_system": false,
			"name": `{"en":"SEO"}`, "content": "[]", "is_indexable": true, "sort_order": 0, "lock_version": 0,
			"published_at": "2026-01-10 09:00:00", "created_at": "2026-01-15 10:00:00", "updated_at": "2026-01-15 10:00:00",
		}); err != nil {
			return err
		}

		return db.Table("tbtop_page_slugs").Insert(client.Context(), db.Values{"page_id": 60, "locale": "en", "slug": "seo", "path": "seo"})
	})
}

func topicIndexed(t *testing.T, client *laraveltest.Client) (inSitemap, noindex bool) {
	t.Helper()
	body := client.Get("/sitemap-1.xml").AssertOK().Body
	inSitemap = strings.Contains(body, "/seo</loc>")
	noindex = inertiaProps(t, client, "/seo")["seo"].(map[string]any)["noindex"] == true

	return inSitemap, noindex
}

func refCount(t *testing.T, client *laraveltest.Client) int {
	t.Helper()
	n, err := db.Table("tbtop_page_refs").WhereEq("target_id", 60).WhereEq("field", "topics").Count(client.Context())
	if err != nil {
		t.Fatal(err)
	}

	return n
}

// A topic no live service picks is noindex and out of the sitemap; once a
// published service picks it in the editor it is indexed, and it is empty
// again when that service is unpublished. The index rebuilds from the pages.
func TestAnEmptyArchiveIsNoindexAndOutOfTheSitemap(t *testing.T) {
	client := blogClient(t)
	panel := admintest.New(t, client.ActingAs(adminUser(t, client, "admin@example.com")).Client, "/admin")
	addTopic(t, client)
	if inSitemap, noindex := topicIndexed(t, client); inSitemap || !noindex {
		t.Fatalf("empty topic: in sitemap %v, noindex %v; want out and noindex", inSitemap, noindex)
	}

	pageEditor(panel, 11).Form("pageEditor").Fill(admintest.Bag{"subtype": "service"}).Submit().AssertHasNoErrors()
	pageEditor(panel, 11).Form("pageEditor").
		Fill(admintest.Bag{"field_service__price": "100 EUR", "field_service__topics": []any{60}}).Submit().AssertHasNoErrors()
	if n := refCount(t, client); n != 1 {
		t.Fatalf("index rows for the topic = %d, want 1", n)
	}
	if inSitemap, noindex := topicIndexed(t, client); !inSitemap || noindex {
		t.Fatalf("picked topic: in sitemap %v, noindex %v; want listed and indexed", inSitemap, noindex)
	}

	exec(t, client, func() error {
		if _, err := db.Table("tbtop_page_refs").Delete(client.Context()); err != nil {
			return err
		}
		_, err := db.Table("tbtop_pages").WhereEq("id", 11).Update(client.Context(), db.Values{"status": "draft"})

		return err
	})
	client.Command("cms:page-refs:rebuild").AssertSuccessful()
	if n := refCount(t, client); n != 1 {
		t.Fatalf("rebuilt index rows for the topic = %d, want 1", n)
	}
	if inSitemap, noindex := topicIndexed(t, client); inSitemap || !noindex {
		t.Errorf("topic of a draft service: in sitemap %v, noindex %v; want out and noindex", inSitemap, noindex)
	}
}
