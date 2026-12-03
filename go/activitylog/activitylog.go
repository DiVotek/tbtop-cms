/*
Package activitylog records who changed what: a port of
spatie/laravel-activitylog for laravel-go. It is a [laravel.Package] that
creates the activity table and listens to the model events of the models it
is given, and a small builder for entries no model event covers (a record
written with db.Table, an action that is no write):

	laravel.Options{Packages: []laravel.Package{
		activitylog.New(activitylog.Config{Models: []activitylog.Subject{
			activitylog.Model[Post](activitylog.Only("title", "slug", "status")),
			activitylog.Model[Category](),
		}}),
	}}

	activitylog.Log(ctx, "published").On("post", post.ID).With("locale", "uk").Save()

	activitylog.Batch(ctx, func(ctx context.Context) error { ... }) // one batch id

An entry is written in the write's own transaction, so it rolls back with it.
The causer is the signed-in user (auth.ID) unless [Config.Causer] says
otherwise; a write with no user is logged without one.
*/
package activitylog

import (
	"context"
	"sync/atomic"

	"go.laravel.com"
	"go.laravel.com/auth"
	"go.laravel.com/db"
	"go.laravel.com/schema"
)

// DefaultTable is the activity table's name unless [Config.Table] sets one.
const DefaultTable = "activity_log"

// DefaultLog is an entry's log name unless one is given.
const DefaultLog = "default"

// Config is the package's setup.
type Config struct {
	// Table is the activity table, DefaultTable when empty.
	Table string
	// Models are the models whose created, updated and deleted events are logged.
	Models []Subject
	// Causer names who made a change: their type and key, ok false for nobody.
	// The default is the signed-in user, typed "user".
	Causer func(ctx context.Context) (typ, id string, ok bool)
	// Migration names the migration that creates the table, so a host that
	// already ran one under another name keeps it. Default "activity_log_create".
	Migration string
}

// settings are what Log reads at write time; set once by Register.
type settings struct {
	table  string
	causer func(ctx context.Context) (string, string, bool)
}

var current atomic.Pointer[settings]

func init() { current.Store(&settings{table: DefaultTable, causer: signedIn}) }

func signedIn(ctx context.Context) (string, string, bool) {
	id := auth.ID(ctx)

	return "user", id, id != ""
}

type pkg struct{ cfg Config }

// New is the package for cfg.
func New(cfg Config) laravel.Package { return pkg{cfg} }

func (p pkg) Register(app *laravel.Registrar) error {
	s := &settings{table: p.cfg.Table, causer: p.cfg.Causer}
	if s.table == "" {
		s.table = DefaultTable
	}
	if s.causer == nil {
		s.causer = signedIn
	}
	current.Store(s)
	name := p.cfg.Migration
	if name == "" {
		name = "activity_log_create"
	}
	app.Migrations(db.Migration{Name: name, Run: func(ctx context.Context) error { return CreateTable(ctx, s.table) }})
	for _, m := range p.cfg.Models {
		app.Listeners(m.listeners()...)
	}

	return nil
}

// CreateTable creates the activity table when it is missing: spatie's
// columns, with string keys so any model and user key fits.
func CreateTable(ctx context.Context, table string) error {
	exists, err := schema.HasTable(ctx, table)
	if err != nil || exists {
		return err
	}

	return schema.Create(ctx, table, func(t *schema.Blueprint) {
		t.ID()
		t.String("log_name").Nullable().Index()
		t.Text("description")
		t.String("subject_type").Nullable()
		t.String("subject_id").Nullable()
		t.String("event").Nullable()
		t.String("causer_type").Nullable()
		t.String("causer_id").Nullable()
		t.JSON("attribute_changes").Nullable()
		t.JSON("properties").Nullable()
		t.Timestamps()
		t.Index("subject_type", "subject_id")
		t.Index("causer_type", "causer_id")
	})
}

// Table is the activity table the package writes.
func Table() string { return current.Load().table }
