package tests

import (
	"strings"
	"testing"

	"go.laravel.com/db"
	"go.laravel.com/laraveltest"
	"go.laravel.com/schema"

	"demo/bootstrap"

	"github.com/DiVotek/tbtop-cms/go/cms"
	"github.com/DiVotek/tbtop/packages/go/admin"
)

// The cms turns on tbtop/admin's media library, as PHP's MediaLibraryPage:
// its tables, its API and a library page under Content.
func TestTheMediaLibraryIsPartOfTheCmsAdmin(t *testing.T) {
	client, panel := blogAdmin(t)
	for _, table := range []string{"tbtop_media", "tbtop_media_folders"} {
		if ok, err := schema.HasTable(client.Context(), table); err != nil || !ok {
			t.Errorf("table %s missing (%v)", table, err)
		}
	}
	if ok, err := schema.HasColumn(client.Context(), "tbtop_media", "source_key"); err != nil || !ok {
		t.Errorf("tbtop_media.source_key missing (%v): Panel.AddMedia's Key needs it", err)
	}
	body := panel.Page("media-library").AssertOK().Response().Body
	if !strings.Contains(body, "mediaLibrary") || !strings.Contains(body, "Media library") {
		t.Errorf("the library page lacks the library or its title")
	}
	if !strings.Contains(panel.Page("cms/pages").AssertOK().Response().Body, `"/admin/media-library"`) {
		t.Error("the nav does not link the media library")
	}
	status(t, client.GetJSON("/admin/api/media"), 200)
}

// With Config.Roles on, an editor of pages picks and adds files through the
// media API but changes or deletes none, and does not open the library; the
// media ability opens both (PHP AuthorizeMediaApi).
func TestRolesLimitTheMediaAPIToPickingForAPageEditor(t *testing.T) {
	editor := editorClient(t, cms.AbilityPages)
	status(t, editor.GetJSON("/admin/api/media"), 200)
	folder := status(t, editor.PostJSON("/admin/api/media/folders", map[string]any{"name": "Covers"}), 201)
	id := asJSON(folder["id"])
	status(t, editor.PatchJSON("/admin/api/media/folders/"+id, map[string]any{"name": "Old"}), 403)
	status(t, editor.DeleteJSON("/admin/api/media/folders/"+id), 403)
	status(t, editor.DeleteJSON("/admin/api/media/999"), 403)
	editorAdmin(t, cms.AbilityPages).Page("media-library").AssertForbidden()

	librarian := editorClient(t, cms.AbilityMedia)
	status(t, librarian.DeleteJSON("/admin/api/media/999"), 404)
	editorAdmin(t, cms.AbilityMedia).Page("media-library").AssertOK()
	status(t, editorClient(t, cms.AbilityDesign).GetJSON("/admin/api/media"), 200)
}

// Away from a page (a JSON route, a mail) the host gets a library item as
// the same <img> a page gets: src, the srcset of its smaller copies, size
// and alt, many in one query; a missing item is left out.
func TestMediaImagesGiveTheSrcsetOutsideAPage(t *testing.T) {
	opts := bootstrap.OptionsWith(nil, nil)
	site := opts.Packages[0].(*cms.CMS)
	client := newTestClient(t, opts, testEnv(t), laraveltest.RefreshDatabase)
	exec(t, client, func() error {
		return db.Table("tbtop_media").Insert(client.Context(), db.Values{
			"id": 1, "name": "cat", "disk": "public", "path": "media/cat.jpg", "mime": "image/jpeg", "size": 10,
			"width": 1200, "height": 800, "alt": "A cat",
			"sizes": `{"w320":{"path":"media/cat-320.jpg","width":320,"height":213}}`,
		})
	})

	images, err := site.MediaImages(client.Context(), []int64{1, 99})
	if err != nil {
		t.Fatal(err)
	}
	if len(images) != 1 {
		t.Fatalf("images = %v, want only id 1", images)
	}
	cat := images[1]
	if cat.Src != "/storage/media/cat.jpg" || cat.Srcset == nil ||
		*cat.Srcset != "/storage/media/cat-320.jpg 320w, /storage/media/cat.jpg 1200w" ||
		cat.Alt == nil || *cat.Alt != "A cat" || cat.Width == nil || *cat.Width != 1200 {
		t.Errorf("image = %+v", cat)
	}
	if _, ok, err := site.MediaImage(client.Context(), 99); ok || err != nil {
		t.Errorf("missing item: ok=%v err=%v", ok, err)
	}
}

// Every variant the library made is there by its profile's name, a crop
// (a cover profile, left out of the srcset) too: a card takes its exact
// 400×400 copy by name.
func TestAMediaImageGivesItsVariantsByName(t *testing.T) {
	opts := bootstrap.OptionsWith(nil, nil)
	site := opts.Packages[0].(*cms.CMS)
	client := newTestClient(t, opts, testEnv(t), laraveltest.RefreshDatabase)
	exec(t, client, func() error {
		return db.Table("tbtop_media").Insert(client.Context(), db.Values{
			"id": 1, "name": "cat", "disk": "public", "path": "media/cat.jpg", "mime": "image/jpeg", "size": 10,
			"width": 1200, "height": 800,
			"sizes": `{"sm":{"path":"media/cat-sm.webp","width":640,"height":427,"mime":"image/webp"},"card":{"path":"media/cat-card.webp","width":400,"height":400,"mime":"image/webp"},"broken":{"width":10}}`,
		})
	})

	cat, ok, err := site.MediaImage(client.Context(), 1)
	if err != nil || !ok {
		t.Fatalf("ok=%v err=%v", ok, err)
	}
	card := cat.Variants["card"]
	if card.URL != "/storage/media/cat-card.webp" || card.Width != 400 || card.Height != 400 {
		t.Errorf("card = %+v", card)
	}
	if cat.Variants["sm"].Width != 640 || len(cat.Variants) != 2 {
		t.Errorf("variants = %+v, want sm and card (a variant without a path is left out)", cat.Variants)
	}
	if cat.Srcset == nil || strings.Contains(*cat.Srcset, "card") {
		t.Errorf("srcset = %v: a crop stays out of it", cat.Srcset)
	}
}

// A linked item (admin.LinkMedia) is a file stored elsewhere: its path and
// its variants' paths are the URLs the page uses.
func TestALinkedMediaImageUsesItsOwnURLs(t *testing.T) {
	opts := bootstrap.OptionsWith(nil, nil)
	site := opts.Packages[0].(*cms.CMS)
	client := newTestClient(t, opts, testEnv(t), laraveltest.RefreshDatabase)
	exec(t, client, func() error {
		return db.Table("tbtop_media").Insert(client.Context(), db.Values{
			"id": 1, "name": "sofa", "disk": admin.MediaLinkDisk, "path": "https://cdn.example.com/sofa.jpg", "mime": "image/jpeg",
			"size": 0, "width": 1200, "height": 800,
			"sizes": `{"sm":{"path":"https://cdn.example.com/sofa-sm.webp","width":640,"height":427,"mime":"image/webp"}}`,
		})
	})
	exec(t, client, func() error {
		return db.Table("tbtop_media").Insert(client.Context(), db.Values{
			"id": 2, "name": "trap", "disk": admin.MediaLinkDisk, "path": "javascript:alert(1)", "mime": "image/jpeg", "size": 0,
		})
	})
	if trap, ok, _ := site.MediaImage(client.Context(), 2); ok {
		t.Errorf("a javascript: link rendered as %q", trap.Src)
	}

	sofa, ok, err := site.MediaImage(client.Context(), 1)
	if err != nil || !ok {
		t.Fatalf("ok=%v err=%v", ok, err)
	}
	if sofa.Src != "https://cdn.example.com/sofa.jpg" || sofa.Variants["sm"].URL != "https://cdn.example.com/sofa-sm.webp" ||
		sofa.Srcset == nil || *sofa.Srcset != "https://cdn.example.com/sofa-sm.webp 640w, https://cdn.example.com/sofa.jpg 1200w" {
		t.Errorf("image = %+v, srcset %v", sofa, sofa.Srcset)
	}
}
