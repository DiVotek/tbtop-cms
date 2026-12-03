package cms

import (
	"fmt"
	"reflect"
	"regexp"
	"strings"
)

// NamedForm is a form block that posts from any live page, not only where an
// editor placed it: a page type's or a layout's template renders it with the
// props of [ResolveContext.FormProps] (a port of PHP HasForm + Forms). The
// block embeds [Accepts] with a typed request (not [Payload]) and declares no
// editor fields. Its Handle, Check and FieldLabels then get the same empty
// [Input] wherever the form posts from, so it behaves the same in both
// places; copy an editor writes (a heading, a consent text) belongs on a block
// that renders the form with rc.FormProps[YourForm]().
//
// FormName is the form's name in its URL (/_cms/forms/{locale}/{page}/{name}):
// letters, digits, - and _, one block per name. A block row of the same id on
// the page wins over the name. A form block without FormName is reachable
// only where it is placed.
type NamedForm interface {
	Block
	FormName() string
}

// FormProps is what a template needs to render a named form: where to POST
// and, when one is set, the honeypot field to leave empty. A placed form
// block gets the same two props.
type FormProps struct {
	Action        string `json:"action"`
	HoneypotField string `json:"honeypotField,omitempty"`
}

// FormProps are the props of the named form T posted from the page being
// rendered; in a layout, the page the layout wraps. An error when T is not a
// registered [NamedForm] or nothing is rendered for a page.
func (rc *ResolveContext) FormProps[T NamedForm]() (FormProps, error) {
	want := reflect.TypeFor[T]()
	entry := rc.site.namedFormOf(want)
	if entry == nil {
		return FormProps{}, fmt.Errorf("cms: FormProps[%s]: not a registered named form (add it to Config.Blocks)", want)
	}
	page := rc.Page
	if page == nil {
		page = rc.formPage
	}
	if page == nil {
		return FormProps{}, fmt.Errorf("cms: FormProps[%s]: no page to post from", want)
	}

	return FormProps{
		Action:        rc.site.formAction(rc.Locales.Locale, page.ID, entry.formName),
		HoneypotField: rc.site.cfg.Forms.honeypot(),
	}, nil
}

// namedFormOf is the registered named form of type t, a value or a pointer
// either way round.
func (c *CMS) namedFormOf(t reflect.Type) *blockEntry {
	for _, name := range c.formNames {
		entry := c.namedForms[name]
		bt := reflect.TypeOf(entry.block)
		if bt == t || (bt.Kind() == reflect.Pointer && bt.Elem() == t) || (t.Kind() == reflect.Pointer && t.Elem() == bt) {
			return entry
		}
	}

	return nil
}

var formNamePattern = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)

// addNamedForm registers a block's FormName, refusing at start what could
// not post by name or would behave differently there.
func (c *CMS) addNamedForm(entry *blockEntry, named NamedForm) error {
	name := named.FormName()
	switch {
	case entry.form == nil:
		return fmt.Errorf("block [%s]: FormName needs a request: embed cms.Accepts[YourRequest]", entry.kind)
	case entry.form.request == reflect.TypeFor[Payload]():
		return fmt.Errorf("block [%s]: a named form cannot take cms.Payload: its fields come from editor values, and a form posted by name has none", entry.kind)
	case !formNamePattern.MatchString(name):
		return fmt.Errorf("block [%s]: form name [%s] may hold only letters, digits, - and _", entry.kind, name)
	}
	if fields := entry.fieldNames(); len(fields) > 0 {
		return fmt.Errorf("block [%s]: a named form declares no editor fields (has %s): its Handle, Check and FieldLabels get an empty Input when it posts by name; put the copy on a block that renders it with rc.FormProps[T]()", entry.kind, strings.Join(fields, ", "))
	}
	if other, taken := c.namedForms[name]; taken {
		return fmt.Errorf("Form [%s] is declared by both [%s] and [%s]", name, other.kind, entry.kind)
	}
	entry.formName = name
	c.namedForms[name] = entry
	c.formNames = append(c.formNames, name)

	return nil
}
