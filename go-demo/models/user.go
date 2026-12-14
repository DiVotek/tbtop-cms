// Package models are the demo host's own models: its users.
package models

import (
	"context"
	"strconv"
	"time"

	"go.laravel.com/auth"
	"go.laravel.com/db"
)

// User is a host user; the cms admin lets in the ones cms:admin:grant named.
type User struct {
	ID              int64      `json:"id"`
	Name            string     `json:"name"`
	Email           string     `json:"email"`
	EmailVerifiedAt *time.Time `json:"email_verified_at"`
	Password        string     `json:"-"`
	RememberToken   *string    `json:"-"`
	CreatedAt       time.Time  `json:"created_at"`
	UpdatedAt       time.Time  `json:"updated_at"`
}

// AuthIdentifier is the id sessions, remember cookies and auth.ID carry.
func (u User) AuthIdentifier() string { return strconv.FormatInt(u.ID, 10) }

// AuthPassword is the password hash.
func (u User) AuthPassword() string { return u.Password }

// AuthRememberToken is the remember token, "" when there is none.
func (u User) AuthRememberToken() string {
	if u.RememberToken == nil {
		return ""
	}
	return *u.RememberToken
}

// CurrentUser is the signed-in user, nil for a guest.
func CurrentUser(ctx context.Context) *User { return auth.User[User](ctx) }

// UserByID is the user with id, nil when there is none: who a cms API
// token acts as on the MCP server.
func UserByID(ctx context.Context, id string) any {
	rows, err := db.Table("users").WhereEq("id", id).Limit(1).Get[User](ctx)
	if err != nil || len(rows) == 0 {
		return nil
	}

	return &rows[0]
}
