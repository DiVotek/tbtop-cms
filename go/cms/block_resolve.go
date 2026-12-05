package cms

import (
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"reflect"
	"slices"
	"strings"

	"github.com/DiVotek/tbtop/packages/go/admin"
)

/* A block's Resolve is found by reflection when the cms starts: its input and
props types are checked and kept (the props type generator reads them), and
the bound method is what a request calls. */

var (
	resolveContextType = reflect.TypeFor[*ResolveContext]()
	inputType          = reflect.TypeFor[Input]()
	errorType          = reflect.TypeFor[error]()
)

// blockResolver is a block's Resolve, checked at registration.
type blockResolver struct {
	method reflect.Value
	// In is the input type: a struct, or Input.
	In reflect.Type
	// Out is the props type as declared.
	Out reflect.Type
}

const resolveSignature = "func(rc *cms.ResolveContext, in YourFields) (YourProps, error), YourFields a struct or cms.Input"

// findResolver is the block's Resolve method; nil without one.
func findResolver(b Block, kind string) (*blockResolver, error) {
	return findTypedMethod(b, "Resolve", "block ["+kind+"]", resolveSignature)
}

// findTypedMethod is owner's method name as a typed resolver, checked:
// func(rc *ResolveContext, in Struct|Input) (Out, error); nil without one.
func findTypedMethod(owner any, name, label, want string) (*blockResolver, error) {
	value := reflect.ValueOf(owner)
	method, ok := value.Type().MethodByName(name)
	if !ok {
		if value.Kind() != reflect.Pointer {
			if _, onPtr := reflect.PointerTo(value.Type()).MethodByName(name); onPtr {
				return nil, fmt.Errorf("%s: %s has a pointer receiver; register &%s{} or use a value receiver", label, name, value.Type().Name())
			}
		}

		return nil, nil
	}
	t := method.Type
	if t.NumIn() != 3 || t.In(1) != resolveContextType || t.NumOut() != 2 || t.Out(1) != errorType || !validInput(t.In(2)) {
		return nil, fmt.Errorf("%s: %s is %s, want %s", label, name, signature(t), want)
	}

	return &blockResolver{method: value.Method(method.Index), In: t.In(2), Out: t.Out(0)}, nil
}

// findFormMethod is findTypedMethod for a method that reads a form's
// fields: each json tag of its input must name one of fields, and with
// object its result must encode as a JSON object.
func findFormMethod(owner any, name, label, want string, fields []admin.Node, object bool) (*blockResolver, error) {
	r, err := findTypedMethod(owner, name, label, want)
	if err != nil || r == nil {
		return r, err
	}
	if object && !objectType(r.Out) {
		return nil, fmt.Errorf("%s: %s returns %s, want %s", label, name, r.Out, want)
	}
	if err := r.checkFields(fieldNamesOf(fields)); err != nil {
		return nil, fmt.Errorf("%s: %w", label, err)
	}

	return r, nil
}

func validInput(t reflect.Type) bool {
	return t == inputType || t.Kind() == reflect.Struct
}

// signature prints a method type without its receiver.
func signature(t reflect.Type) string { return funcSignature(t, 1) }

// funcSignature prints a func type from its in'th parameter on.
func funcSignature(t reflect.Type, from int) string {
	var in, out []string
	for i := from; i < t.NumIn(); i++ {
		in = append(in, t.In(i).String())
	}
	for i := range t.NumOut() {
		out = append(out, t.Out(i).String())
	}
	result := strings.Join(out, ", ")
	if len(out) > 1 {
		result = "(" + result + ")"
	}

	return "func(" + strings.Join(in, ", ") + ") " + result
}

// checkFields reports an input field whose json name is not a form field.
func (r *blockResolver) checkFields(form []string) error {
	if r.In == inputType {
		return nil
	}
	var errs []error
	for _, f := range jsonFields(r.In) {
		if !slices.Contains(form, f.name) {
			errs = append(errs, fmt.Errorf("%s.%s (json %q) is not a field of its form (%s)", r.In.Name(), f.goName, f.name, strings.Join(form, ", ")))
		}
	}

	return errors.Join(errs...)
}

// jsonField is a struct field as encoding/json names it.
type jsonField struct {
	name, goName string
	typ          reflect.Type
	omitEmpty    bool
}

// jsonFields are the fields encoding/json reads and writes, embedded
// structs flattened.
func jsonFields(t reflect.Type) []jsonField {
	var out []jsonField
	for i := range t.NumField() {
		f := t.Field(i)
		tag := f.Tag.Get("json")
		if tag == "-" {
			continue
		}
		name, opts, _ := strings.Cut(tag, ",")
		if f.Anonymous && name == "" {
			inner := f.Type
			if inner.Kind() == reflect.Pointer {
				inner = inner.Elem()
			}
			if inner.Kind() == reflect.Struct {
				out = append(out, jsonFields(inner)...)

				continue
			}
		}
		if !f.IsExported() {
			continue
		}
		if name == "" {
			name = f.Name
		}
		out = append(out, jsonField{name: name, goName: f.Name, typ: f.Type, omitEmpty: strings.Contains(","+opts+",", ",omitempty,") || strings.Contains(","+opts+",", ",omitzero,")})
	}

	return out
}

// call decodes in into the input type and runs Resolve.
func (r *blockResolver) call(rc *ResolveContext, in Input) (any, error) {
	arg := reflect.ValueOf(in)
	if r.In != inputType {
		arg = decodeInput(rc, in, r.In)
	}
	out := r.method.Call([]reflect.Value{reflect.ValueOf(rc), arg})
	if err, _ := out[1].Interface().(error); err != nil {
		return nil, err
	}

	return out[0].Interface(), nil
}

// decodeInput decodes the stored values into a new T. A value that does not
// decode into its field (a number where the struct wants text) leaves that
// field zero and logs a warning; the others still decode.
func decodeInput(rc *ResolveContext, in Input, t reflect.Type) reflect.Value {
	ptr := reflect.New(t)
	raw, err := json.Marshal(map[string]any(in))
	if err == nil && json.Unmarshal(raw, ptr.Interface()) == nil {
		return ptr.Elem()
	}
	ptr = reflect.New(t)
	for key, value := range in {
		one, err := json.Marshal(map[string]any{key: value})
		if err == nil {
			err = json.Unmarshal(one, ptr.Interface())
		}
		if err != nil {
			slog.WarnContext(rc, "block.input_field_invalid", "type", t.String(), "field", key, "error", err)
		}
	}

	return ptr.Elem()
}
