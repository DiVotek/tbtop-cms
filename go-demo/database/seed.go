package database

import (
	"context"
	"encoding/json"
	"maps"
	"os"
	"slices"

	laravel "go.laravel.com"
	"go.laravel.com/db"
	"go.laravel.com/schema"
)

// Seeders fill the demo for a manual look: `db:seed --class=demo` loads the
// PHP blog golden fixture (home, a category, articles, a redirect) into the
// cms tables. Run cms:install afterwards for the other system pages, and
// cms:admin:create for an admin.
var Seeders = []laravel.Seeder{{Name: "demo", Run: seedDemo}}

// demoFixture is the fixture db:seed loads, from go-demo's directory.
const demoFixture = "../tests/Golden/fixtures/blog/input.json"

// demoSkipped are the fixture's tables the demo leaves out: its publisher
// user, profile and token stand for the PHP host's own.
var demoSkipped = []string{"users", "tbtop_user_profiles", "personal_access_tokens"}

func seedDemo(ctx context.Context) error {
	raw, err := os.ReadFile(demoFixture)
	if err != nil {
		return err
	}
	var input struct {
		Tables map[string][]map[string]any `json:"tables"`
	}
	if err := json.Unmarshal(raw, &input); err != nil {
		return err
	}
	for _, table := range slices.Sorted(maps.Keys(input.Tables)) {
		if slices.Contains(demoSkipped, table) {
			continue
		}
		columns, err := schema.Columns(ctx, table)
		if err != nil {
			return err
		}
		known := map[string]bool{}
		for _, c := range columns {
			known[c.Name] = true
		}
		for _, row := range input.Tables[table] {
			values := db.Values{}
			for k, v := range row {
				if !known[k] {
					continue
				}
				// A whole JSON number goes in as an integer.
				if f, ok := v.(float64); ok && f == float64(int64(f)) {
					v = int64(f)
				}
				if k == "created_by" || k == "updated_by" || k == "user_id" {
					v = nil
				}
				values[k] = v
			}
			if err := db.Table(table).Insert(ctx, values); err != nil {
				return err
			}
		}
	}

	return nil
}
