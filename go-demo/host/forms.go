package host

import (
	"context"
	"errors"
	"strconv"

	"github.com/DiVotek/tbtop/packages/go/admin"
	"go.laravel.com/auth"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"github.com/DiVotek/tbtop-cms/go/cms"
)

// Callback asks for a phone number and hands it to a CRM after saving it.
type Callback struct {
	cms.Accepts[CallbackRequest]
}

// CallbackRequest is what Callback submits.
type CallbackRequest struct {
	Phone string `json:"phone"`
	// Note is checked and goes to the CRM, but is not kept in the inbox.
	Note string `json:"note" inbox:"-"`
}

func (f *CallbackRequest) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Phone, rule.Required, rule.Max(40)),
		rule.Field(&f.Note, rule.Max(200)),
	)
}

// Authorize refuses a request the CRM has banned (X-Banned), to show a 403.
func (CallbackRequest) Authorize(r *web.Request) error {
	return auth.Allow(r.Header.Get("X-Banned") == "")
}

func (Callback) Kind() string { return "callback" }
func (Callback) Form(s *admin.S) []admin.Node {
	return []admin.Node{s.Text("heading").Translatable()}
}

// Check rejects a number the block's own list blocks.
func (Callback) Check(_ *cms.SubmitContext, in cms.Input, r *CallbackRequest) (validation.Errors, error) {
	var failed validation.Errors
	if r.Phone == in.Text("blocked") && r.Phone != "" {
		failed.Add("phone", "This number cannot ask for a callback.")
	}

	return failed, nil
}

// Handle saves, then calls the CRM; the CRM is down for 000 and 999 is
// refused before anything is saved.
func (Callback) Handle(sc *cms.SubmitContext, _ cms.Input, r *CallbackRequest) error {
	if r.Phone == "999" {
		return errors.New("the CRM refused the number")
	}
	submission, err := sc.Save(r)
	if err != nil {
		return err
	}
	if r.Phone == "000" {
		return errors.New("the CRM is down")
	}

	return submission.Mark(cms.LeadProcessed)
}

// Survey is a form built from its own values: one text answer per question.
type Survey struct {
	cms.Accepts[cms.Payload]
}

func (Survey) Kind() string { return "survey" }
func (Survey) Form(s *admin.S) []admin.Node {
	return []admin.Node{s.Tags("questions")}
}

// FieldLabels are the questions, keyed q1, q2…
func (Survey) FieldLabels(_ context.Context, in cms.Input, _ string) []cms.FieldLabel {
	var out []cms.FieldLabel
	for i, q := range in.Strings("questions") {
		out = append(out, cms.FieldLabel{Name: "q" + strconv.Itoa(i+1), Label: q})
	}

	return out
}

// Check makes the first question required.
func (Survey) Check(_ *cms.SubmitContext, _ cms.Input, p *cms.Payload) (validation.Errors, error) {
	var failed validation.Errors
	if s, _ := (*p)["q1"].(string); s == "" {
		failed.Add("q1", "The first question needs an answer.")
	}

	return failed, nil
}

// ServiceOrder is the order form every service page ends with: the service
// template draws it from page.fields.order (Service.ResolveFields), editors
// never place it. A cms.NamedForm: it posts by its name from any live page.
type ServiceOrder struct {
	cms.Accepts[ServiceOrderRequest]
}

// ServiceOrderRequest is what ServiceOrder submits.
type ServiceOrderRequest struct {
	Phone string `json:"phone"`
}

func (f *ServiceOrderRequest) Rules() validation.Rules {
	return validation.For(f, rule.Field(&f.Phone, rule.Required, rule.Max(40)))
}

func (ServiceOrder) Kind() string               { return "service-order" }
func (ServiceOrder) Label() string              { return "Service order" }
func (ServiceOrder) Form(*admin.S) []admin.Node { return nil }
func (ServiceOrder) FormName() string           { return "service-order" }

// FieldLabels name the phone for the inbox; a named form has no editor
// values, so they do not read in.
func (ServiceOrder) FieldLabels(_ context.Context, _ cms.Input, _ string) []cms.FieldLabel {
	return []cms.FieldLabel{{Name: "phone", Label: "Phone number"}}
}
