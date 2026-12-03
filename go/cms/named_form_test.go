package cms

import (
	"reflect"
	"strings"
	"testing"

	"github.com/DiVotek/tbtop/packages/go/admin"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
)

type orderRequest struct {
	Phone string `json:"phone"`
}

func (f *orderRequest) Rules() validation.Rules {
	return validation.For(f, rule.Field(&f.Phone, rule.Required))
}

type order struct {
	Accepts[orderRequest]
	name string
}

func (order) Kind() string               { return "order" }
func (order) Form(*admin.S) []admin.Node { return nil }
func (o order) FormName() string         { return o.name }

type orderTwin struct{ order }

func (orderTwin) Kind() string { return "order-twin" }

type namedNoRequest struct{}

func (namedNoRequest) Kind() string               { return "plain" }
func (namedNoRequest) Form(*admin.S) []admin.Node { return nil }
func (namedNoRequest) FormName() string           { return "plain" }

type namedPayload struct{ Accepts[Payload] }

func (namedPayload) Kind() string               { return "survey" }
func (namedPayload) Form(*admin.S) []admin.Node { return nil }
func (namedPayload) FormName() string           { return "survey" }

type namedWithFields struct{ Accepts[orderRequest] }

func (namedWithFields) Kind() string { return "signup" }
func (namedWithFields) Form(s *admin.S) []admin.Node {
	return []admin.Node{s.Text("heading"), s.Text("consent")}
}
func (namedWithFields) FormName() string { return "signup" }

// A named form that could not post by name, or would behave differently
// there than where it is placed, is a start error (PHP Forms refuses a
// duplicate name).
func TestANamedFormIsCheckedAtStart(t *testing.T) {
	for _, c := range []struct {
		blocks []Block
		want   string
	}{
		{[]Block{order{name: "ServiceOrder"}, orderTwin{order{name: "ServiceOrder"}}}, "Form [ServiceOrder] is declared by both [order] and [order-twin]"},
		{[]Block{order{name: "service order"}}, "block [order]: form name [service order] may hold only letters, digits, - and _"},
		{[]Block{order{name: ""}}, "block [order]: form name [] may hold only"},
		{[]Block{order{name: "a/b"}}, "form name [a/b] may hold only"},
		{[]Block{namedNoRequest{}}, "block [plain]: FormName needs a request: embed cms.Accepts[YourRequest]"},
		{[]Block{namedPayload{}}, "block [survey]: a named form cannot take cms.Payload"},
		{[]Block{namedWithFields{}}, "block [signup]: a named form declares no editor fields (has heading, consent)"},
	} {
		if _, err := build(Config{Blocks: c.blocks}); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("build = %v, want %q", err, c.want)
		}
	}
	c, err := build(Config{Blocks: []Block{order{name: "Service_Order-1"}, &orderTwin{order{name: "other"}}}})
	if err != nil {
		t.Fatal(err)
	}
	if e := c.namedFormOf(reflect.TypeFor[order]()); e == nil || e.formName != "Service_Order-1" {
		t.Errorf("order not found by its type")
	}
	if e := c.namedFormOf(reflect.TypeFor[orderTwin]()); e == nil || e.formName != "other" {
		t.Errorf("a block registered by pointer is not found by its value type")
	}
}
