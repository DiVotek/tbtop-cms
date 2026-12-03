package cms

import (
	"context"
	"fmt"
	"net/mail"
	"strconv"
	"strings"
	"unicode/utf8"

	"flag"

	laravel "go.laravel.com"
	"go.laravel.com/console"
	"go.laravel.com/db"
	"go.laravel.com/hash"
	"go.laravel.com/str"
)

/* cms:admin:create / grant / revoke on the host's users table
(Config.UsersTable, Laravel's users shape: integer id, name, email,
password). A host on other keys calls CMS.GrantAdmin itself. */

func emailArgument() []laravel.Argument {
	return []laravel.Argument{{Name: "EMAIL", Description: "The user's email", Required: true}}
}

// findUser is the id of the user with email, "" when there is none.
func (c *CMS) findUser(ctx context.Context, email string) (string, error) {
	ids, err := db.Table(c.cfg.UsersTable).WhereEq("email", email).Limit(1).Pluck[int64](ctx, "id")
	if err != nil || len(ids) == 0 {
		return "", err
	}

	return strconv.FormatInt(ids[0], 10), nil
}

// isEmail is FILTER_VALIDATE_EMAIL in spirit: one address, a dotted domain.
func isEmail(email string) bool {
	addr, err := mail.ParseAddress(email)
	if err != nil || addr.Address != email {
		return false
	}
	_, domain, _ := strings.Cut(email, "@")

	return strings.Contains(domain, ".")
}

type adminCreateCommand struct {
	name, password string
}

func (*adminCreateCommand) Name() string { return "cms:admin:create" }
func (*adminCreateCommand) Description() string {
	return "Create a CMS admin user, or give an existing user CMS admin access"
}
func (*adminCreateCommand) Arguments() []laravel.Argument { return emailArgument() }

func (cmd *adminCreateCommand) Flags(flags *flag.FlagSet) {
	flags.StringVar(&cmd.name, "name", "", "The user's `name` (default: the email)")
	flags.StringVar(&cmd.password, "password", "", "The `password` (default: a generated one, printed once)")
}

func (cmd *adminCreateCommand) Run(ctx context.Context, out *console.Console) error {
	c := From(ctx)
	email := out.Args[0]
	userID, err := c.findUser(ctx, email)
	if err != nil {
		return err
	}
	if userID == "" {
		if userID, err = cmd.createUser(ctx, c, out, email); err != nil || userID == "" {
			return err
		}
	}

	return c.grant(ctx, out, email, userID)
}

func (cmd *adminCreateCommand) createUser(ctx context.Context, c *CMS, out *console.Console, email string) (string, error) {
	if !isEmail(email) {
		out.Error("The email must be a valid email address.")

		return "", console.Exit(1)
	}
	if cmd.password != "" && utf8.RuneCountInString(cmd.password) < 8 {
		out.Error("The password must be at least 8 characters.")

		return "", console.Exit(1)
	}
	plain := cmd.password
	if plain == "" {
		plain = str.Password(20)
	}
	hashed, err := hash.Make(ctx, plain)
	if err != nil {
		return "", err
	}
	name := cmd.name
	if name == "" {
		name = email
	}
	at := now(ctx)
	id, err := db.Table(c.cfg.UsersTable).InsertGetID(ctx, db.Values{
		"name": name, "email": email, "password": hashed, "created_at": at, "updated_at": at,
	})
	if err != nil {
		return "", err
	}
	if cmd.password == "" {
		out.Info("Generated password: " + plain)
	}

	return strconv.FormatInt(id, 10), nil
}

func (c *CMS) grant(ctx context.Context, out *console.Console, email, userID string) error {
	_, owner, err := c.GrantAdmin(ctx, userID)
	if err != nil {
		return err
	}
	suffix := ""
	if owner {
		suffix = " (the owner)"
	}
	out.Info(fmt.Sprintf("Granted CMS admin access to %s%s.", email, suffix))
	c.warnManaged(out, email)

	return nil
}

// warnManaged tells the operator the profile row does not decide access
// while Config.IsAdmin is set (PHP's CmsAdmin warning).
func (c *CMS) warnManaged(out *console.Console, email string) {
	if c.accessManaged() {
		out.Warn(email + " is checked by Config.IsAdmin; access is controlled there, not by this profile row.")
	}
}

type adminGrantCommand struct{}

func (adminGrantCommand) Name() string                  { return "cms:admin:grant" }
func (adminGrantCommand) Description() string           { return "Give an existing user CMS admin access" }
func (adminGrantCommand) Arguments() []laravel.Argument { return emailArgument() }

func (adminGrantCommand) Run(ctx context.Context, out *console.Console) error {
	c := From(ctx)
	email := out.Args[0]
	userID, err := c.findUser(ctx, email)
	if err != nil {
		return err
	}
	if userID == "" {
		out.Error("No user found for " + email + ".")

		return console.Exit(1)
	}

	return c.grant(ctx, out, email, userID)
}

type adminRevokeCommand struct{}

func (adminRevokeCommand) Name() string { return "cms:admin:revoke" }
func (adminRevokeCommand) Description() string {
	return "Take CMS admin access from a user (never from the owner)"
}
func (adminRevokeCommand) Arguments() []laravel.Argument { return emailArgument() }

func (adminRevokeCommand) Run(ctx context.Context, out *console.Console) error {
	c := From(ctx)
	email := out.Args[0]
	userID, err := c.findUser(ctx, email)
	if err != nil {
		return err
	}
	if userID == "" {
		out.Error("No user found for " + email + ".")

		return console.Exit(1)
	}
	revoked, err := c.RevokeAdmin(ctx, userID)
	if err != nil {
		return err
	}
	switch revoked {
	case RevokedOwner:
		out.Error(email + " is the protected owner and cannot be revoked.")

		return console.Exit(1)
	case RevokedNotAdmin:
		// Config.IsAdmin decides, so a missing profile row is not "no access".
		if !c.accessManaged() {
			out.Warn(email + " has no CMS admin access; nothing to revoke.")

			return nil
		}
		c.warnManaged(out, email)
		out.Info("Revoked CMS admin access from " + email + ".")
	default:
		c.warnManaged(out, email)
		out.Info("Revoked CMS admin access from " + email + ".")
	}

	return nil
}
