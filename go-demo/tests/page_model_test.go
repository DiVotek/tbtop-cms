package tests

import (
	"testing"

	"github.com/DiVotek/tbtop-cms/go/cms"
	"go.laravel.com/eventtest"
	"go.laravel.com/model"
)

// Page writes go through the PageRow model: a host hears a create, a publish
// (an update whose status moves to published) and a trash.
func TestPageWritesDispatchModelEvents(t *testing.T) {
	client := blogClient(t)
	heard := eventtest.New(client, eventtest.Only(
		model.Created[cms.PageRow]{}, model.Updated[cms.PageRow]{}, model.Deleted[cms.PageRow]{},
	))
	as := client.WithToken(goldenToken)

	created := status(t, as.PostJSON(api+"/pages", map[string]any{
		"parent_id": 10, "translations": map[string]any{"en": map[string]any{"name": "Short lived"}, "uk": map[string]any{"name": "Недовго"}},
	}), 201)
	id := int64(created["id"].(float64))
	heard.AssertDispatched(func(e model.Created[cms.PageRow]) bool {
		return e.Model.ID == id && e.Model.Status == "draft" && e.Model.ParentID != nil && *e.Model.ParentID == 10
	})

	status(t, as.PostJSON(api+"/pages/"+asJSON(id)+"/publish", map[string]any{}), 200)
	heard.AssertDispatched(func(e model.Updated[cms.PageRow]) bool {
		change, ok := e.Changed("status")

		return e.Model.ID == id && ok && change.Old == "draft" && change.New == "published"
	})

	draft := status(t, as.PostJSON(api+"/pages", map[string]any{
		"parent_id": 10, "translations": map[string]any{"en": map[string]any{"name": "Shorter"}},
	}), 201)
	id = int64(draft["id"].(float64))
	status(t, as.DeleteJSON(api+"/pages/"+asJSON(id)), 204)
	heard.AssertDispatched(func(e model.Updated[cms.PageRow]) bool {
		_, trashed := e.Changed("deleted_at")

		return e.Model.ID == id && trashed && e.Model.DeletedAt != nil
	})
}
