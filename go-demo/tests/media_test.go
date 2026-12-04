package tests

import (
	"strings"
	"testing"

	"go.laravel.com/schema"

	"github.com/DiVotek/tbtop-cms/go/cms"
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
