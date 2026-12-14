package activitylog

import (
	"context"
	"reflect"
	"slices"

	"go.laravel.com"
	"go.laravel.com/db"
	"go.laravel.com/model"
)

// Subject is a model whose writes are logged; make one with [Model].
type Subject interface{ listeners() []laravel.Listener }

// Option adjusts how a model is logged.
type Option func(*modelOptions)

type modelOptions struct {
	typ, log     string
	only, except []string
	events       []string
}

// Only logs just these columns: their values on create and delete, and an
// update only when one of them changed.
func Only(columns ...string) Option { return func(o *modelOptions) { o.only = columns } }

// Except leaves these columns out, on top of created_at and updated_at.
func Except(columns ...string) Option {
	return func(o *modelOptions) { o.except = append(o.except, columns...) }
}

// As names the subject type, the model's Go type name by default.
func As(typ string) Option { return func(o *modelOptions) { o.typ = typ } }

// InLog puts the model's entries in the named log.
func InLog(log string) Option { return func(o *modelOptions) { o.log = log } }

// Events limits which of created, updated and deleted are logged.
func Events(events ...string) Option { return func(o *modelOptions) { o.events = events } }

type subject[T any] struct{ o modelOptions }

// Model logs T's created, updated and deleted model events (model.Create,
// model.Update, model.Delete and friends); a write through db.Table fires
// none, so log those with [Log].
func Model[T any](opts ...Option) Subject {
	o := modelOptions{
		typ: reflect.TypeFor[T]().Name(), log: DefaultLog,
		except: []string{"created_at", "updated_at"}, events: []string{"created", "updated", "deleted"},
	}
	for _, opt := range opts {
		opt(&o)
	}

	return subject[T]{o}
}

func (s subject[T]) listeners() []laravel.Listener {
	var out []laravel.Listener
	if slices.Contains(s.o.events, "created") {
		out = append(out, laravel.ListenAtDispatch(func(ctx context.Context, e model.Created[T]) error {
			return s.entry(ctx, "created", e.Model).Changes(nil, s.attributes(e.Model)).Save()
		}))
	}
	if slices.Contains(s.o.events, "updated") {
		out = append(out, laravel.ListenAtDispatch(func(ctx context.Context, e model.Updated[T]) error {
			old, now := map[string]any{}, map[string]any{}
			for _, c := range e.Changes {
				if s.logs(c.Column) {
					old[c.Column], now[c.Column] = c.Old, c.New
				}
			}
			if len(now) == 0 {
				return nil
			}

			return s.entry(ctx, "updated", e.Model).Changes(old, now).Save()
		}))
	}
	if slices.Contains(s.o.events, "deleted") {
		out = append(out, laravel.ListenAtDispatch(func(ctx context.Context, e model.Deleted[T]) error {
			return s.entry(ctx, "deleted", e.Model).Changes(s.attributes(e.Model), nil).Save()
		}))
	}

	return out
}

func (s subject[T]) entry(ctx context.Context, event string, m T) *Entry {
	return Log(ctx, event).In(s.o.log).On(s.o.typ, keyOf(m))
}

func (s subject[T]) logs(column string) bool {
	if slices.Contains(s.o.except, column) {
		return false
	}

	return len(s.o.only) == 0 || slices.Contains(s.o.only, column)
}

// attributes are m's logged columns and values.
func (s subject[T]) attributes(m T) map[string]any {
	v := reflect.ValueOf(m)
	for v.Kind() == reflect.Pointer {
		v = v.Elem()
	}
	out := map[string]any{}
	for _, f := range db.Fields(v.Type()) {
		if s.logs(f.Column) && f.Column != "id" {
			out[f.Column] = v.FieldByIndex(f.Index).Interface()
		}
	}

	return out
}

// keyOf is m's ID field.
func keyOf(m any) any {
	v := reflect.ValueOf(m)
	for v.Kind() == reflect.Pointer {
		v = v.Elem()
	}
	f, err := model.KeyField(v.Type())
	if err != nil {
		return nil
	}

	return v.FieldByIndex(f.Index).Interface()
}
