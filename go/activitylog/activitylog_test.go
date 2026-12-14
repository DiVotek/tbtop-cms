package activitylog_test

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"go.laravel.com"
	"go.laravel.com/db"
	"go.laravel.com/db/sqlite"
	"go.laravel.com/laraveltest"
	"go.laravel.com/model"
	"go.laravel.com/schema"

	"github.com/DiVotek/tbtop-cms/go/activitylog"
)

type post struct {
	ID    int64
	Title string
	Slug  string
	Views int
}

func (post) TableName() string { return "posts" }

type causerKey struct{}

func app(t *testing.T, models ...activitylog.Subject) *laraveltest.Client {
	t.Helper()

	return laraveltest.New(t, laravel.Options{
		Drivers: []db.Driver{sqlite.Driver},
		Config:  laraveltest.Config(),
		Packages: []laravel.Package{activitylog.New(activitylog.Config{
			Models: models,
			Causer: func(ctx context.Context) (string, string, bool) {
				id, ok := ctx.Value(causerKey{}).(string)

				return "user", id, ok
			},
		})},
		Migrations: []db.Migration{{Name: "posts", Run: func(ctx context.Context) error {
			return schema.Create(ctx, "posts", func(t *schema.Blueprint) {
				t.ID()
				t.String("title")
				t.String("slug")
				t.Integer("views")
			})
		}}},
	}, laraveltest.Env(map[string]string{"DATABASE_URL": "sqlite:" + t.TempDir() + "/test.sqlite"}), laraveltest.RefreshDatabase)
}

type activity struct {
	ID               int64
	LogName          *string
	Description      string
	SubjectType      *string
	SubjectID        *string
	Event            *string
	CauserType       *string
	CauserID         *string
	AttributeChanges *string
	Properties       *string
}

func activities(t *testing.T, ctx context.Context) []activity {
	t.Helper()
	rows, err := db.Table(activitylog.DefaultTable).OrderBy("id").Get[activity](ctx)
	if err != nil {
		t.Fatal(err)
	}

	return rows
}

func decode(t *testing.T, raw *string) map[string]any {
	t.Helper()
	out := map[string]any{}
	if raw != nil {
		if err := json.Unmarshal([]byte(*raw), &out); err != nil {
			t.Fatal(err)
		}
	}

	return out
}

func str(p *string) string {
	if p == nil {
		return ""
	}

	return *p
}

// A logged model's create, update and delete each write one entry with the
// changed columns, the subject and the causer; an update of columns it does
// not log writes none.
func TestAModelsWritesAreLogged(t *testing.T) {
	client := app(t, activitylog.Model[post](activitylog.Only("title", "slug"), activitylog.As("post"), activitylog.InLog("blog")))
	ctx := context.WithValue(client.Context(), causerKey{}, "7")

	p := &post{Title: "Hello", Slug: "hello"}
	if err := model.Create(ctx, p); err != nil {
		t.Fatal(err)
	}
	if err := model.Update(ctx, p, db.Values{"title": "Hi"}); err != nil {
		t.Fatal(err)
	}
	if err := model.Update(ctx, p, db.Values{"views": 3}); err != nil {
		t.Fatal(err)
	}
	if err := model.Delete(ctx, p); err != nil {
		t.Fatal(err)
	}

	rows := activities(t, ctx)
	if len(rows) != 3 {
		t.Fatalf("entries = %d, want created, updated, deleted", len(rows))
	}
	for i, event := range []string{"created", "updated", "deleted"} {
		r := rows[i]
		if str(r.Event) != event || str(r.LogName) != "blog" || str(r.SubjectType) != "post" || str(r.SubjectID) != "1" ||
			str(r.CauserType) != "user" || str(r.CauserID) != "7" {
			t.Errorf("entry %d = %+v", i, r)
		}
	}
	if got := decode(t, rows[0].AttributeChanges); got["attributes"].(map[string]any)["title"] != "Hello" || got["old"] != nil {
		t.Errorf("created changes = %v", got)
	}
	updated := decode(t, rows[1].AttributeChanges)
	if updated["old"].(map[string]any)["title"] != "Hello" || updated["attributes"].(map[string]any)["title"] != "Hi" {
		t.Errorf("updated changes = %v", updated)
	}
	if _, ok := updated["attributes"].(map[string]any)["views"]; ok {
		t.Errorf("an unlogged column is in the changes: %v", updated)
	}
	if got := decode(t, rows[2].AttributeChanges); got["old"].(map[string]any)["slug"] != "hello" {
		t.Errorf("deleted changes = %v", got)
	}
}

// An entry rolls back with the write it logs.
func TestAnEntryRollsBackWithItsWrite(t *testing.T) {
	client := app(t, activitylog.Model[post]())
	ctx := client.Context()
	boom := errors.New("boom")
	err := db.Transaction(ctx, func(ctx context.Context) error {
		if err := model.Create(ctx, &post{Title: "Gone", Slug: "gone"}); err != nil {
			return err
		}

		return boom
	})
	if !errors.Is(err, boom) {
		t.Fatal(err)
	}
	if rows := activities(t, ctx); len(rows) != 0 {
		t.Errorf("entries = %v", rows)
	}
}

// A manual entry carries its subject, changes and properties; a batch gives
// its entries one id, and an entry with nobody signed in has no causer.
func TestAManualEntryAndABatch(t *testing.T) {
	client := app(t)
	ctx := client.Context()
	err := activitylog.Batch(ctx, func(ctx context.Context) error {
		if err := activitylog.Log(ctx, "published").On("page", 4).With("locale", "uk").Save(); err != nil {
			return err
		}

		return activitylog.Log(ctx, "updated").On("page", 4).Changes(map[string]any{"a": 1}, map[string]any{"a": 2}).
			By("admin", "9").In("cms").Save()
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := activitylog.Log(ctx, "pruned").Description("Pruned the log").Save(); err != nil {
		t.Fatal(err)
	}

	rows := activities(t, ctx)
	if len(rows) != 3 {
		t.Fatalf("entries = %d", len(rows))
	}
	first, second := decode(t, rows[0].Properties), decode(t, rows[1].Properties)
	if first["locale"] != "uk" || first["batch"] == nil || first["batch"] != second["batch"] {
		t.Errorf("batch properties = %v / %v", first, second)
	}
	if rows[0].CauserID != nil || str(rows[1].CauserID) != "9" || str(rows[1].LogName) != "cms" {
		t.Errorf("causers = %+v / %+v", rows[0], rows[1])
	}
	if rows[2].Properties != nil || rows[2].Description != "Pruned the log" || rows[2].SubjectType != nil {
		t.Errorf("plain entry = %+v", rows[2])
	}
}
