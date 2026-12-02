// Package handlers are the demo host's sign-in: the host owns its users and
// the sign-in, the cms only decides which signed-in users reach its admin.
package handlers

import (
	"errors"
	"strings"

	"go.laravel.com/auth"
	"go.laravel.com/inertia"
	"go.laravel.com/rate"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"github.com/DiVotek/tbtop-cms/go/cms"
)

// Login is the sign-in form.
type Login struct {
	Email    string `json:"email"`
	Password string `json:"password"`
	Remember bool   `json:"remember"`
}

func (f *Login) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Email, rule.Required, rule.Email),
		rule.Field(&f.Password, rule.Required),
	)
}

const (
	failed    = "These credentials do not match our records."
	throttled = "Too many login attempts. Please try again in :seconds seconds."
)

// tries is how many failed sign-ins an email gets from one IP in a minute.
var tries = rate.PerMinute(5)

// ShowLogin renders the sign-in page.
func ShowLogin(*web.Request) *web.Response { return inertia.Render("Login", nil) }

// StoreLogin signs a cms admin in and sends them where they were going. As
// PHP's LoginPage: 5 failures a minute per email and IP, cleared by a
// success; a user without cms admin access gets the wrong-password error and
// stays a guest, so the form does not tell who has an account.
func StoreLogin(r *web.Request) *web.Response {
	form, err := r.Validate[Login]()
	if err != nil {
		return web.Fail(err)
	}
	key := "login|" + strings.ToLower(form.Email) + "|" + r.IP()
	if _, err := rate.Check(r, key, tries); err != nil {
		if tooMany, ok := errors.AsType[*rate.TooManyAttemptsError](err); ok {
			return web.Fail(tooMany.On("email", throttled))
		}

		return web.Fail(err)
	}
	if err := signIn(r, form); err != nil {
		if hit := rate.Hit(r, key, tries); hit != nil {
			return web.Fail(hit)
		}

		return web.Fail(err)
	}
	if err := rate.Clear(r, key); err != nil {
		return web.Fail(err)
	}

	return auth.RedirectIntended("/admin")
}

// signIn signs in a user with cms admin access, nobody else.
func signIn(r *web.Request, form Login) error {
	if err := auth.Attempt(r, form.Email, form.Password, form.Remember); err != nil {
		return err
	}
	admin, err := cms.From(r.Context()).IsAdmin(r.Context(), auth.ID(r.Context()))
	if err == nil && admin {
		return nil
	}
	if out := auth.Logout(r); out != nil {
		return out
	}
	if err != nil {
		return err
	}

	return &web.InputError{Fields: validation.Errors{{Field: "email", Messages: []string{failed}}}}
}
