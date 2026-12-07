package cms

import (
	"errors"
	"unicode/utf8"

	"github.com/DiVotek/tbtop/packages/go/admin"
)

// importMedia is POST /media: one library item imported from a public url
// through the admin's own import (allowed hosts, public addresses only, size
// and type, variants). A refusal is a 422 with the library's message.
func (a *apiCall) importMedia() (apiAnswer, error) {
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
	if p := a.c.panel; p == nil || p.Media == nil {
		return apiMessage(404, "Not Found."), nil
	}
	item, refusal, err := a.importFile(link, name, alt)
	if err != nil {
		return apiAnswer{}, err
	}
	if refusal != "" {
		return apiMessage(422, refusal), nil
	}

	return apiJSON(201, Obj("id", item.ID, "url", a.c.absoluteMediaURL(item.URL))), nil
}

// importFile imports the file at link into the library; refusal is the
// library's message when it refuses the file.
func (a *apiCall) importFile(link, name, alt string) (admin.MediaItem, string, error) {
	p := a.c.panel
	if p == nil || p.Media == nil {
		return admin.MediaItem{}, "The site has no media library.", nil
	}
	item, err := p.ImportMedia(a, admin.MediaImport{URL: link, Name: name, Alt: alt})
	var refusal *admin.MediaRefusal
	if errors.As(err, &refusal) {
		return item, (&admin.Ctx{Locale: "en"}).Trans("media.errors." + refusal.Reason), nil
	}

	return item, "", err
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
