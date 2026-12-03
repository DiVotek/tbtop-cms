package cms

import (
	"errors"
	"unicode/utf8"

	"github.com/DiVotek/tbtop/packages/go/admin"
)

// importMedia is POST /media (PHP MediaController): one library item
// imported from a public url through the admin's own import (allowed hosts,
// public addresses only, size and type, variants). A token that reaches no
// page may not fill the library either. A refusal is a 422 with the
// library's message.
func (a *apiCall) importMedia() (apiAnswer, error) {
	if !a.token.scope.reachesAnything() {
		return apiOutOfScope(), nil
	}
	var errs apiErrors
	link := a.mediaString(&errs, "url", 2048, true)
	if link != "" && !isWebURL(link) {
		errs.add("url", "The url field must be a valid URL.")
	}
	name := a.mediaString(&errs, "name", 255, false)
	alt := a.mediaString(&errs, "alt", 255, false)
	if !errs.empty() {
		return apiInvalid(&errs), nil
	}
	p := a.c.panel
	if p == nil || p.Media == nil {
		return apiMessage(404, "Not Found."), nil
	}
	item, err := p.ImportMedia(a, admin.MediaImport{URL: link, Name: name, Alt: alt})
	var refusal *admin.MediaRefusal
	if errors.As(err, &refusal) {
		return apiMessage(422, (&admin.Ctx{Locale: "en"}).Trans("media.errors."+refusal.Reason)), nil
	}
	if err != nil {
		return apiAnswer{}, err
	}

	return apiJSON(201, Obj("id", item.ID, "url", a.c.absoluteMediaURL(item.URL))), nil
}

// mediaString is a string field of POST media: required or nullable, at
// most max characters.
func (a *apiCall) mediaString(errs *apiErrors, key string, max int, required bool) string {
	value, present := a.input[key]
	if required && isMissing(value, present) {
		errs.add(key, msgRequired(key))

		return ""
	}
	if value == nil {
		return ""
	}
	s, ok := value.(string)
	switch {
	case !ok:
		errs.add(key, msgNotString(key))
	case utf8.RuneCountInString(s) > max:
		errs.add(key, msgMax(key, max))
	default:
		return s
	}

	return ""
}
