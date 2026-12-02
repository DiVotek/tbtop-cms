package cms

import (
	"encoding/json"
	"log/slog"
	"reflect"

	"github.com/DiVotek/tbtop/packages/go/admin"
)

// FieldType is a cms field kind with its own stored form and resolve. link,
// pages, richtext, media and collection are built in; a host adds its own in
// Config.FieldTypes and builds its fields with [Field].
//
//	type Stars struct{}
//
//	func (Stars) Kind() string { return "stars" }
//
//	func (Stars) Field(s *admin.S, name string) admin.Field { return s.Slider(name) }
//
//	func (Stars) Resolve(rc *cms.ResolveContext, v cms.Value, f admin.Field) (any, error) {
//		var n int
//		if err := v.Bind(&n); err != nil {
//			return nil, err
//		}
//		return min(n, 5), nil
//	}
//
// A stored value that does not bind, or a Resolve that returns an error,
// logs a warning and resolves to null; the block's other fields are not
// affected.
type FieldType interface {
	// Kind is the key the registry knows the type by.
	Kind() string
	// Field is the admin field for name. Use [Field] in a form: it also marks the kind.
	Field(s *admin.S, name string) admin.Field
	// Resolve is the prop of one stored value. Lookups go through rc
	// (rc.Page(id)), which reads each one once per request.
	Resolve(rc *ResolveContext, v Value, f admin.Field) (any, error)
}

// FieldEditor adjusts a field type's field for the page editor (option
// search, locales); the field is used as is otherwise.
type FieldEditor interface {
	Editor(f admin.Field, ec *EditorContext) admin.Field
}

// FieldMarker is the wire option naming a cms field type that rides on an
// admin kind (a pages field is a select on the wire); field types are looked
// up by it before the wire kind.
const FieldMarker = "cmsField"

// Field is a field of type T named name, ready for a block's Form. When T
// rides on an admin kind, the field is marked with cmsField.
func Field[T FieldType](s *admin.S, name string) admin.Field {
	var t T
	field := t.Field(s, name)
	if field.FieldKind() != t.Kind() {
		setOption(field, FieldMarker, t.Kind())
	}

	return field
}

// setOption calls the field's fluent Set(key, value).
func setOption(field admin.Field, key string, value any) {
	method := reflect.ValueOf(field).MethodByName("Set")
	if !method.IsValid() {
		return
	}
	method.Call([]reflect.Value{reflect.ValueOf(key), reflect.ValueOf(&value).Elem()})
}

// Value is one stored field value, untrusted: what an editor or an import wrote.
type Value struct{ raw any }

// NewValue wraps a decoded JSON value.
func NewValue(raw any) Value { return Value{raw: raw} }

// Raw is the decoded JSON value (map, slice, string, float64, bool or nil).
func (v Value) Raw() any { return v.raw }

// IsBlank reports null, a blank string, an empty list or map, or an empty
// richtext document.
func (v Value) IsBlank() bool { return IsBlank(v.raw) }

// Bind decodes the value into dst; a blank value leaves dst as it is.
func (v Value) Bind(dst any) error {
	if v.IsBlank() {
		return nil
	}
	raw, err := json.Marshal(v.raw)
	if err != nil {
		return err
	}

	return json.Unmarshal(raw, dst)
}

func resolveFieldType(t FieldType, rc *ResolveContext, value any, field admin.Field) any {
	prop, err := t.Resolve(rc, NewValue(value), field)
	if err != nil {
		slog.WarnContext(rc, "cms.field_resolve_failed", "kind", t.Kind(), "field", field.FieldName(), "error", err)

		return nil
	}
	out, err := toJSONValue(prop)
	if err != nil {
		slog.WarnContext(rc, "cms.field_prop_invalid", "kind", t.Kind(), "field", field.FieldName(), "error", err)

		return nil
	}

	return out
}

// fieldAccess is the read side every admin field kind carries; admin.Field
// itself only exposes the name and kind.
type fieldAccess interface {
	Option(key string) any
	IsTranslatable() bool
	DefaultValue() any
	LabelText() string
}

func access(f admin.Field) fieldAccess {
	if a, ok := f.(fieldAccess); ok {
		return a
	}
	return noAccess{}
}

type noAccess struct{}

func (noAccess) Option(string) any    { return nil }
func (noAccess) IsTranslatable() bool { return false }
func (noAccess) DefaultValue() any    { return nil }
func (noAccess) LabelText() string    { return "" }
