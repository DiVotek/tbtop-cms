package cms

import (
	"errors"
	"strings"

	"go.laravel.com/auth"
	"go.laravel.com/rate"
	"go.laravel.com/validation"
	"go.laravel.com/web"

	"github.com/DiVotek/tbtop-cms/go/cms/lang"
)

// signInTries is how many failed sign-ins an email gets from one IP in a minute.
var signInTries = rate.PerMinute(5)

// SignIn signs a cms admin in: 5 failed attempts a
// minute per email and IP (cleared by a success), and a user without cms
// admin access gets the wrong-password error and stays a guest, so the form
// does not tell who has an account. A refusal is a validation error on
// "email" (web.Fail(err) shows it under the field); any other error fails the
// request. The host's handler validates its form and redirects:
//
//	func StoreLogin(r *web.Request) *web.Response {
//		form, err := r.Validate[Login]()
//		if err != nil {
//			return web.Fail(err)
//		}
//		if err := cms.SignIn(r, form.Email, form.Password, form.Remember); err != nil {
//			return web.Fail(err)
//		}
//
//		return auth.RedirectIntended("/admin")
//	}
func SignIn(r *web.Request, email, password string, remember bool) error {
	locale := signInLocale(r)
	key := "login|" + strings.ToLower(email) + "|" + r.IP()
	if _, err := rate.Check(r, key, signInTries); err != nil {
		if tooMany, ok := errors.AsType[*rate.TooManyAttemptsError](err); ok {
			return tooMany.On("email", lang.T(locale, "login.errors.throttle"))
		}

		return err
	}
	if err := attemptAdmin(r, email, password, remember, locale); err != nil {
		if hit := rate.Hit(r, key, signInTries); hit != nil {
			return hit
		}

		return err
	}

	return rate.Clear(r, key)
}

// attemptAdmin signs in a user with cms admin access, nobody else.
func attemptAdmin(r *web.Request, email, password string, remember bool, locale string) error {
	refused := &web.InputError{Fields: validation.Errors{{Field: "email", Messages: []string{lang.T(locale, "login.errors.failed")}}}}
	if err := auth.Attempt(r, email, password, remember); err != nil {
		// The framework words it in English only.
		if _, mismatch := errors.AsType[*web.InputError](err); mismatch {
			return refused
		}

		return err
	}
	c := From(r.Context())
	allowed, err := c.IsAdmin(r.Context(), auth.ID(r.Context()))
	var profile *profileRow
	if err == nil && allowed {
		profile, err = c.store.adminProfile(r.Context(), auth.ID(r.Context()))
	}
	if err == nil && allowed {
		seedLocale(r, profile)

		return nil
	}
	if out := auth.Logout(r); out != nil {
		return out
	}
	if err != nil {
		return err
	}

	return refused
}

// seedLocale gives the fresh session the profile's admin locale, or none so the
// panel's default applies, over whatever the guest picked on the sign-in page.
func seedLocale(r *web.Request, profile *profileRow) {
	if !r.HasSession() {
		return
	}
	if profile != nil && profile.Locale != nil && *profile.Locale != "" {
		r.Session().Put(sessionLocale, *profile.Locale)

		return
	}
	r.Session().Forget(sessionLocale)
}

// signInLocale is the admin locale the session holds, else the panel's.
func signInLocale(r *web.Request) string {
	if r.HasSession() {
		if locale, ok := r.Session().Get(sessionLocale).(string); ok {
			return lang.Bundled(locale)
		}
	}

	return lang.Bundled(From(r.Context()).defaultUILocale())
}
