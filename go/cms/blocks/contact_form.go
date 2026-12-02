package blocks

import (
	"strings"

	"github.com/DiVotek/tbtop/packages/go/admin"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"

	"github.com/DiVotek/tbtop-cms/go/cms"
	"github.com/DiVotek/tbtop-cms/go/cms/lang"
)

// ContactForm is an anonymous contact form: the editor writes the copy; the
// name, email and message fields are built in. A submission is saved and
// mails the global notification recipients. Register it as
// cms.WithResolve(blocks.ContactForm{}).
type ContactForm struct {
	cms.Accepts[ContactRequest]
}

// ContactRequest is what the contact form submits.
type ContactRequest struct {
	Name    string `json:"name"`
	Email   string `json:"email"`
	Message string `json:"message"`
}

func (f *ContactRequest) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Name, rule.Required, rule.Max(200)),
		rule.Field(&f.Email, rule.Required, rule.Email, rule.Max(200)),
		rule.Field(&f.Message, rule.Required, rule.Max(5000)),
	)
}

// ContactField is one of the form's built-in fields, as the frontend renders it.
type ContactField struct {
	Name     string `json:"name"`
	Label    string `json:"label"`
	Type     string `json:"type"`
	Required bool   `json:"required"`
}

// ContactFormProps are ContactForm's props.
type ContactFormProps struct {
	Heading        string         `json:"heading"`
	SubmitLabel    string         `json:"submitLabel"`
	SuccessMessage string         `json:"successMessage"`
	Fields         []ContactField `json:"fields"`
}

var contactFields = []ContactField{
	{Name: "name", Type: "text", Required: true},
	{Name: "email", Type: "email", Required: true},
	{Name: "message", Type: "textarea", Required: true},
}

func (ContactForm) Kind() string     { return "ContactForm" }
func (ContactForm) Label() string    { return "Contact form" }
func (ContactForm) Category() string { return "forms" }
func (ContactForm) Description() string {
	return "Anonymous contact form. You edit the copy; the name, email, and message fields are built in. Submissions mail the global notification recipients."
}

func (ContactForm) Form(s *admin.S) []admin.Node {
	return []admin.Node{
		s.Text("heading").Label("Heading").Translatable(),
		s.Text("submitLabel").Label("Submit button label").Translatable(),
		s.Textarea("successMessage").Label("Success message").Translatable(),
	}
}

func (ContactForm) Resolve(rc *cms.ResolveContext, in cms.Input) (any, error) {
	locale := rc.Locale()
	copyOr := func(key, fallback string) string {
		if s, ok := cms.PHPString(in[key]); ok && strings.TrimSpace(s) != "" {
			return s
		}

		return lang.T(locale, "forms.contact."+fallback)
	}

	return ContactFormProps{
		Heading:        copyOr("heading", "heading"),
		SubmitLabel:    copyOr("submitLabel", "submit"),
		SuccessMessage: copyOr("successMessage", "success"),
		Fields:         FieldLabels(locale),
	}, nil
}

// FieldLabels names the built-in fields in the inbox and notifications.
func (ContactForm) FieldLabels(_ cms.Input, locale string) []cms.FieldLabel {
	out := make([]cms.FieldLabel, len(contactFields))
	for i, f := range FieldLabels(locale) {
		out[i] = cms.FieldLabel{Name: f.Name, Label: f.Label}
	}

	return out
}

// FieldLabels are the built-in fields with their labels in locale.
func FieldLabels(locale string) []ContactField {
	out := make([]ContactField, len(contactFields))
	for i, f := range contactFields {
		f.Label = lang.T(locale, "forms.contact.fields."+f.Name)
		out[i] = f
	}

	return out
}

func (ContactForm) Markdown(props cms.Props, mc *cms.MarkdownContext) (string, bool) {
	md := mc.Heading(props.String("heading"), 2) + "\n\n" + mc.Text(lang.T(mc.Locale(), "llms.markdown.form"))

	return strings.TrimSpace(md), true
}
