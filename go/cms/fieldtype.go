package cms

import (
	"encoding/json"
	"fmt"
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
//	func (Stars) Field(s *admin.S, name string) *admin.SliderField { return s.Slider(name) }
//
//	func (Stars) Resolve(rc *cms.ResolveContext, v cms.Value, f admin.Field) (int, error) {
//		var n int
//		if err := v.Bind(&n); err != nil {
//			return 0, err
//		}
//		return min(n, 5), nil
//	}
//
// Besides Kind, a field type has two methods the cms finds when it starts
// (a wrong signature fails the start with the type's kind):
//
//	Field(s *admin.S, name string) F   // F an admin field: *admin.SelectField, *admin.CustomField...
//	Resolve(rc *cms.ResolveContext, v cms.Value, f admin.Field) (P, error)
//
// P is the prop's type, which `cms:blocks:types` prints for the frontend.
// Lookups go through rc (rc.Load), which batches them across the page.
// A stored value that does not bind, or a Resolve that returns an error,
// logs a warning and resolves to null; the block's other fields are not
// affected.
type FieldType interface {
	// Kind is the key the registry knows the type by.
	Kind() string
}

// FieldTypeOf is a field type whose fields are F, what [Field] builds.
type FieldTypeOf[F FluentField[F]] interface {
	FieldType
	Field(s *admin.S, name string) F
}

// FluentField is an admin field kind with its fluent setters (Label,
// Required...) returning itself.
type FluentField[F any] interface {
	admin.Field
	Set(key string, value any) F
}

// FieldEditor adjusts a field type's field for the page editor (option
// search, locales); the field is used as is otherwise. Change f in place: a
// new field returned for a field inside a section or a repeater row is put in
// its place too, but in place keeps every option the form set.
type FieldEditor interface {
	Editor(f admin.Field, ec *EditorContext) admin.Field
}

// FieldMarker is the wire option naming a cms field type that rides on an
// admin kind (a pages field is a select on the wire); field types are looked
// up by it before the wire kind.
const FieldMarker = "cmsField"

// Field is a field of type T named name, ready for a block's Form, typed as
// T builds it, so the admin's setters chain on:
//
//	cms.Field[Products](s, "products").Label("Products").Required()
//
// When T rides on an admin kind, the field is marked with cmsField.
func Field[T FieldTypeOf[F], F FluentField[F]](s *admin.S, name string) F {
	var t T
	field := t.Field(s, name)
	if field.FieldKind() != t.Kind() {
		field = field.Set(FieldMarker, t.Kind())
	}

	return field
}

// fieldTypeEntry is a registered field type and its methods, bound at start.
type fieldTypeEntry struct {
	t       FieldType
	field   func(s *admin.S, name string) admin.Field
	resolve func(rc *ResolveContext, v Value, f admin.Field) (any, error)
	// Value is the prop's declared type.
	Value reflect.Type
}

var (
	adminSType     = reflect.TypeFor[*admin.S]()
	adminFieldType = reflect.TypeFor[admin.Field]()
	valueType      = reflect.TypeFor[Value]()
)

func newFieldTypeEntry(t FieldType) (*fieldTypeEntry, error) {
	v := reflect.ValueOf(t)
	field, ok := v.Type().MethodByName("Field")
	if !ok || field.Type.NumIn() != 3 || field.Type.In(1) != adminSType || field.Type.In(2).Kind() != reflect.String ||
		field.Type.NumOut() != 1 || !field.Type.Out(0).Implements(adminFieldType) {
		got := "missing"
		if ok {
			got = signature(field.Type)
		}

		return nil, fmt.Errorf("field type [%s]: Field is %s, want func(s *admin.S, name string) F, F an admin field", t.Kind(), got)
	}
	resolve, ok := v.Type().MethodByName("Resolve")
	if !ok || resolve.Type.NumIn() != 4 || resolve.Type.In(1) != resolveContextType || resolve.Type.In(2) != valueType ||
		resolve.Type.In(3) != adminFieldType || resolve.Type.NumOut() != 2 || resolve.Type.Out(1) != errorType {
		got := "missing"
		if ok {
			got = signature(resolve.Type)
		}

		return nil, fmt.Errorf("field type [%s]: Resolve is %s, want func(rc *cms.ResolveContext, v cms.Value, f admin.Field) (P, error)", t.Kind(), got)
	}
	fieldFn, resolveFn := v.Method(field.Index), v.Method(resolve.Index)

	return &fieldTypeEntry{
		t:     t,
		Value: resolve.Type.Out(0),
		field: func(s *admin.S, name string) admin.Field {
			return fieldFn.Call([]reflect.Value{reflect.ValueOf(s), reflect.ValueOf(name)})[0].Interface().(admin.Field)
		},
		resolve: func(rc *ResolveContext, val Value, f admin.Field) (any, error) {
			out := resolveFn.Call([]reflect.Value{reflect.ValueOf(rc), reflect.ValueOf(val), reflect.ValueOf(&f).Elem()})
			err, _ := out[1].Interface().(error)

			return out[0].Interface(), err
		},
	}, nil
}

func (e *fieldTypeEntry) editor() (FieldEditor, bool) {
	ed, ok := e.t.(FieldEditor)

	return ed, ok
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

func resolveFieldType(t *fieldTypeEntry, rc *ResolveContext, value any, field admin.Field) any {
	prop, err := t.resolve(rc, NewValue(value), field)
	if err != nil {
		slog.WarnContext(rc, "cms.field_resolve_failed", "kind", t.t.Kind(), "field", field.FieldName(), "error", err)

		return nil
	}
	out, err := toJSONValue(prop)
	if err != nil {
		slog.WarnContext(rc, "cms.field_prop_invalid", "kind", t.t.Kind(), "field", field.FieldName(), "error", err)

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

// setCustom sets an option on a custom-kind field (link, collection).
func setCustom(field admin.Field, key string, value any) {
	if f, ok := field.(interface {
		Set(key string, value any) *admin.CustomField
	}); ok {
		f.Set(key, value)
	}
}

// setOption calls the field's fluent Set(key, value), whatever kind it is:
// admin.Field has no setter of its own.
func setOption(field admin.Field, key string, value any) {
	method := reflect.ValueOf(field).MethodByName("Set")
	if !method.IsValid() {
		return
	}
	method.Call([]reflect.Value{reflect.ValueOf(key), reflect.ValueOf(&value).Elem()})
}
