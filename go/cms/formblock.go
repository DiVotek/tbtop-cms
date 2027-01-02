package cms

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"

	"go.laravel.com/validation"
	"go.laravel.com/web"
)

// Accepts makes a block a form block: embed it with the typed request its
// form submits, cms.Accepts[ContactRequest]. R is a laravel-go form: a
// struct with json tags, a Rules method and, if it needs one, Authorize. A
// submit is validated into an R exactly as r.Validate[R]() does, then handed
// to the block's [FormHandler] Handle, or saved to the inbox when the block
// has none. Handle, Check and FieldLabels are checked against R when the cms
// starts: a wrong signature is a start error, not a hook never called. So is
// an R with a [web.Upload] field on a block without Handle: the inbox keeps a
// file's name and size, never the file. Its props get action (where to POST) and honeypotField.
//
// A form whose fields are known only at runtime (a form builder) takes
// [Payload] as R.
type Accepts[R any] struct{}

// FormHandler is a form block's own handling of a valid submission, in place
// of the default [SubmitContext.Save]. Call sc.Save first and reach outside
// (a CRM, a queue) after it: an error after the save marks the stored row
// failed and the visitor still sees success, so they do not send it twice;
// an error before it shows the visitor a generic error and keeps nothing.
// A submitted file is the one thing to store before the save, on a private
// disk: laravel-go deletes it when the response ends (README, "Files in a
// form"). An admin's retry runs Handle again without the file.
type FormHandler[R any] interface {
	Handle(sc *SubmitContext, in Input, r *R) error
}

// FormChecker is a form block's own checks of a submission, from its stored
// values in the submit locale, after R passed its rules. Returned errors are
// shown to the visitor as R's are. A [Payload] form names its fields here
// and in [FieldLabeler].
type FormChecker[R any] interface {
	Check(sc *SubmitContext, in Input, r *R) (validation.Errors, error)
}

// FieldLabeler names a form's fields in locale (ctx carries the
// translations) for the inbox and the notifications, in the order they are
// shown. A field without a label shows
// its name. A [Payload] form keeps only the fields labeled here.
type FieldLabeler interface {
	FieldLabels(ctx context.Context, in Input, locale string) []FieldLabel
}

// FieldLabel is a submitted field's name and label.
type FieldLabel struct {
	Name, Label string
}

// Payload is the request of a form whose fields are not known at compile
// time: every submitted field, of which only those the block labels
// ([FieldLabeler]) are kept. It has no rules: the block checks it in a
// [FormChecker]. Anyone may submit.
type Payload map[string]any

func (Accepts[R]) formSpec() *formSpec {
	return &formSpec{
		request: reflect.TypeFor[R](),
		hooks: map[string]reflect.Type{
			"Handle":      reflect.TypeFor[FormHandler[R]](),
			"Check":       reflect.TypeFor[FormChecker[R]](),
			"FieldLabels": reflect.TypeFor[FieldLabeler](),
		},
		take: func(r *web.Request, sc *SubmitContext, block Block, in Input) error {
			form, err := bindForm[R](r, block, in, sc.Locale)
			if err != nil {
				return err
			}
			if checker, ok := block.(FormChecker[R]); ok {
				failed, err := checker.Check(sc, in, form)
				if err != nil {
					return err
				}
				if len(failed) > 0 {
					return &web.InputError{Fields: failed}
				}
			}

			return runHandler(sc, block, in, form)
		},
		rerun: func(sc *SubmitContext, block Block, in Input, payload []byte) error {
			var form R
			if err := json.Unmarshal(payload, &form); err != nil {
				return &handlerError{err: errors.New("the stored submission no longer fits the form's request: " + err.Error())}
			}

			return runHandler(sc, block, in, &form)
		},
	}
}

// bindForm is the submitted R, validated; a Payload keeps its labeled fields.
func bindForm[R any](r *web.Request, block Block, in Input, locale string) (*R, error) {
	var form R
	payload, isPayload := any(&form).(*Payload)
	if !isPayload {
		if err := r.ValidateInto(&form); err != nil {
			return nil, err
		}

		return &form, nil
	}
	all := map[string]any{}
	if err := r.BindInto(&all); err != nil {
		return nil, err
	}
	*payload = Payload{}
	if labeler, ok := block.(FieldLabeler); ok {
		for _, f := range labeler.FieldLabels(r, in, locale) {
			if v, ok := all[f.Name]; ok {
				(*payload)[f.Name] = v
			}
		}
	}

	return &form, nil
}

// runHandler is the block's Handle, else the default save. Its error is the
// block's: what settle turns into a failed row or a generic message.
func runHandler[R any](sc *SubmitContext, block Block, in Input, form *R) error {
	var err error
	if handler, ok := block.(FormHandler[R]); ok {
		err = handler.Handle(sc, in, form)
	} else {
		_, err = sc.Save(form)
	}
	if err != nil {
		return &handlerError{err: err}
	}

	return nil
}

// handlerError is a FormHandler (or the default save) that failed, as opposed
// to a submission the cms rejected (invalid, forbidden).
type handlerError struct{ err error }

func (e *handlerError) Error() string { return e.err.Error() }
func (e *handlerError) Unwrap() error { return e.err }

// formBlock is a block that embeds Accepts.
type formBlock interface{ formSpec() *formSpec }

// formSpec is what the cms reads off a form block.
type formSpec struct {
	// request is the R of Accepts[R].
	request reflect.Type
	// take validates a submit and hands it to the block.
	take func(r *web.Request, sc *SubmitContext, block Block, in Input) error
	// rerun hands a stored payload to the block again (an admin's retry).
	rerun func(sc *SubmitContext, block Block, in Input, payload []byte) error
	// hooks are the block's optional methods by name, as the interface each must satisfy.
	hooks map[string]reflect.Type
}

var submitContextType = reflect.TypeFor[*SubmitContext]()

// checkFormHooks refuses at start a form hook (Handle, Check, FieldLabels)
// whose signature does not match the block's request, and a Handle or Check
// on a block that accepts no request: either would never be called. A request
// with an upload needs a Handle: the default save would lose the file.
func checkFormHooks(b Block, kind string, form *formSpec) error {
	t := reflect.TypeOf(b)
	for _, name := range []string{"Handle", "Check", "FieldLabels"} {
		method, ok := t.MethodByName(name)
		if !ok {
			continue
		}
		if form == nil {
			if name != "FieldLabels" && method.Type.NumIn() > 1 && method.Type.In(1) == submitContextType {
				return fmt.Errorf("block [%s]: %s needs a request: embed cms.Accepts[YourRequest]", kind, name)
			}

			continue
		}
		if want := form.hooks[name]; !t.Implements(want) {
			return fmt.Errorf("block [%s]: %s is %s, want %s", kind, name, signature(method.Type), hookSignature(want))
		}
	}
	if form == nil {
		return nil
	}
	if _, ok := t.MethodByName("Handle"); !ok {
		if field := uploadField(form.request, map[reflect.Type]bool{}); field != "" {
			return fmt.Errorf("block [%s]: %s.%s is a file and the block has no Handle: the inbox does not keep files, so it would be lost; store it in a Handle, %s", kind, form.request, field, hookSignature(form.hooks["Handle"]))
		}
	}

	return nil
}

var uploadType = reflect.TypeFor[web.Upload]()

// uploadField is the path of the first field of t a submitted file binds to,
// nested structs, lists and maps included; "" when t takes no file.
func uploadField(t reflect.Type, seen map[reflect.Type]bool) string {
	t = elemType(t)
	if t.Kind() != reflect.Struct || seen[t] {
		return ""
	}
	seen[t] = true
	for i := range t.NumField() {
		f := t.Field(i)
		if (!f.IsExported() && !f.Anonymous) || f.Tag.Get("json") == "-" {
			continue
		}
		ft := elemType(f.Type)
		if ft == uploadType {
			return f.Name
		}
		if inner := uploadField(ft, seen); inner != "" {
			return f.Name + "." + inner
		}
	}

	return ""
}

// pointee is t without its pointers; nil for nil.
func pointee(t reflect.Type) reflect.Type {
	for t != nil && t.Kind() == reflect.Pointer {
		t = t.Elem()
	}

	return t
}

// elemType is what t points to or holds: a pointer's, list's or map's element.
func elemType(t reflect.Type) reflect.Type {
	for {
		switch t.Kind() {
		case reflect.Pointer, reflect.Slice, reflect.Array, reflect.Map:
			t = t.Elem()
		default:
			return t
		}
	}
}

// hookSignature prints an interface's one method as the block declares it.
func hookSignature(iface reflect.Type) string { return funcSignature(iface.Method(0).Type, 0) }
