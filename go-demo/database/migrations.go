// Package database holds the demo host's own migrations.
package database

import (
	"context"

	"go.laravel.com/db"
	"go.laravel.com/schema"
	"go.laravel.com/session"
)

// Migrations are the host's users and sessions tables and its shop.
var Migrations = []db.Migration{
	{Name: "0001_01_01_000000_create_users_table", Run: createUsers},
	{Name: "2026_12_03_000000_create_shop_tables", Run: createShop},
}

func createShop(ctx context.Context) error {
	err := schema.Create(ctx, "categories", func(t *schema.Blueprint) {
		t.ID()
		t.String("name")
		t.Timestamps()
	})
	if err != nil {
		return err
	}

	return schema.Create(ctx, "products", func(t *schema.Blueprint) {
		t.ID()
		t.ForeignID("category_id").Index()
		t.String("name")
		t.Boolean("archived").Default(false)
		t.Timestamps()
	})
}

func createUsers(ctx context.Context) error {
	err := schema.Create(ctx, "users", func(t *schema.Blueprint) {
		t.ID()
		t.String("name")
		t.String("email").Unique()
		t.Timestamp("email_verified_at").Nullable()
		t.String("password")
		t.RememberToken()
		t.Timestamps()
	})
	if err != nil {
		return err
	}

	return session.CreateTable(ctx)
}
