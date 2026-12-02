// Package handlers are the demo host's sign-in: the host owns its users and
// the sign-in, the cms only decides which signed-in users reach its admin.
package handlers

import (
	"go.laravel.com/auth"
	"go.laravel.com/inertia"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"
)

// Login is the sign-in form.
type Login struct {
	Email    string `json:"email" transform:"lowercase"`
	Password string `json:"password"`
	Remember bool   `json:"remember"`
}

func (f *Login) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Email, rule.Required, rule.Email),
		rule.Field(&f.Password, rule.Required),
	)
}

// ShowLogin renders the sign-in page.
func ShowLogin(*web.Request) *web.Response { return inertia.Render("Login", nil) }

// StoreLogin signs the user in and sends them where they were going.
func StoreLogin(r *web.Request) *web.Response {
	form, err := r.Validate[Login]()
	if err != nil {
		return web.Fail(err)
	}
	if err := auth.Attempt(r, form.Email, form.Password, form.Remember); err != nil {
		return web.Fail(err)
	}

	return auth.RedirectIntended("/admin")
}
