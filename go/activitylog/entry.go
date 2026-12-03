package activitylog

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"time"

	"github.com/google/uuid"
	"go.laravel.com/db"
)

// Entry is one activity being built; [Entry.Save] writes it.
type Entry struct {
	ctx                     context.Context
	log, event, description string
	subjectType, subjectID  string
	causerType, causerID    string
	causerSet, noCauser     bool
	old, attributes         map[string]any
	properties              map[string]any
}

// Log starts an entry for event (created, published, ...) in the default log.
func Log(ctx context.Context, event string) *Entry {
	return &Entry{ctx: ctx, log: DefaultLog, event: event, description: event, properties: map[string]any{}}
}

// In puts the entry in the named log (one per package or feature).
func (e *Entry) In(log string) *Entry { e.log = log; return e }

// On names the record the entry is about.
func (e *Entry) On(typ string, id any) *Entry {
	e.subjectType, e.subjectID = typ, keyString(id)

	return e
}

// By names who made the change instead of [Config.Causer]'s answer.
func (e *Entry) By(typ string, id any) *Entry {
	e.causerType, e.causerID, e.causerSet = typ, keyString(id), true

	return e
}

// Anonymous logs the entry without a causer.
func (e *Entry) Anonymous() *Entry { e.noCauser = true; return e }

// Description replaces the entry's text, the event by default.
func (e *Entry) Description(text string) *Entry { e.description = text; return e }

// Changes are the changed attributes, their values before and after; a nil
// old is a record that did not exist (created), a nil after one that is gone.
func (e *Entry) Changes(old, attributes map[string]any) *Entry {
	e.old, e.attributes = old, attributes

	return e
}

// With adds a custom property.
func (e *Entry) With(key string, value any) *Entry { e.properties[key] = value; return e }

// WithAll adds custom properties.
func (e *Entry) WithAll(props map[string]any) *Entry { maps.Copy(e.properties, props); return e }

// Save writes the entry, in ctx's transaction when there is one.
func (e *Entry) Save() error {
	s := current.Load()
	props := maps.Clone(e.properties)
	if batch := batchOf(e.ctx); batch != "" {
		props["batch"] = batch
	}
	values := db.Values{
		"log_name": e.log, "description": e.description, "event": nullable(e.event),
		"subject_type": nullable(e.subjectType), "subject_id": nullable(e.subjectID),
		"causer_type": nil, "causer_id": nil,
		"attribute_changes": nil, "properties": nil,
	}
	switch {
	case e.noCauser:
	case e.causerSet:
		values["causer_type"], values["causer_id"] = e.causerType, e.causerID
	default:
		if typ, id, ok := s.causer(e.ctx); ok {
			values["causer_type"], values["causer_id"] = typ, id
		}
	}
	changes := map[string]any{}
	if e.attributes != nil {
		changes["attributes"] = e.attributes
	}
	if e.old != nil {
		changes["old"] = e.old
	}
	var err error
	if len(changes) > 0 {
		if values["attribute_changes"], err = jsonText(changes); err != nil {
			return err
		}
	}
	if len(props) > 0 {
		if values["properties"], err = jsonText(props); err != nil {
			return err
		}
	}
	now := time.Now().UTC()
	values["created_at"], values["updated_at"] = now, now

	return db.Table(s.table).Insert(e.ctx, values)
}

type batchKey struct{}

// Batch runs fn with a batch id every entry saved through its ctx carries in
// properties.batch, so the entries of one operation read as one. A nested
// Batch keeps the outer id.
func Batch(ctx context.Context, fn func(ctx context.Context) error) error {
	if batchOf(ctx) != "" {
		return fn(ctx)
	}

	return fn(context.WithValue(ctx, batchKey{}, uuid.NewString()))
}

func batchOf(ctx context.Context) string {
	id, _ := ctx.Value(batchKey{}).(string)

	return id
}

func keyString(id any) string {
	switch v := id.(type) {
	case nil:
		return ""
	case string:
		return v
	case fmt.Stringer:
		return v.String()
	}

	return fmt.Sprint(id)
}

func nullable(s string) any {
	if s == "" {
		return nil
	}

	return s
}

func jsonText(v any) (string, error) {
	b, err := json.Marshal(v)

	return string(b), err
}
