package cms

import (
	"context"
	"errors"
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

/* cms:admin:create / grant / revoke / password on the host's users table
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
	} else {
		cmd.warnExisting(out, email)
	}

	return c.grant(ctx, out, email, userID)
}

// warnExisting tells the operator an existing user keeps their password and
// name: create only grants access, cms:admin:password changes the password.
func (cmd *adminCreateCommand) warnExisting(out *console.Console, email string) {
	ignored := ""
	switch {
	case cmd.password != "" && cmd.name != "":
		ignored = " --password and --name were ignored."
	case cmd.password != "":
		ignored = " --password was ignored."
	case cmd.name != "":
		ignored = " --name was ignored."
	}
	out.Warn(fmt.Sprintf("%s already exists: the password and the name are unchanged.%s Set a new password with cms:admin:password %s.", email, ignored, email))
}

func (cmd *adminCreateCommand) createUser(ctx context.Context, c *CMS, out *console.Console, email string) (string, error) {
	if !isEmail(email) {
		out.Error("The email must be a valid email address.")

		return "", console.Exit(1)
	}
	if cmd.password != "" && tooShort(cmd.password) {
		out.Error(passwordTooShort)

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

// passwordTooShort is the rule PHP's command and the Users form share.
const passwordTooShort = "The password must be at least 8 characters."

func tooShort(password string) bool { return utf8.RuneCountInString(password) < 8 }

// adminPasswordCommand sets a new password for an existing user: typed
// without echo, or generated and printed once when the answer is empty or
// nobody can type (a non-interactive shell, such as flyctl ssh -C). A new
// hash ends every session and "remember me" cookie of the user, since each
// carries a fingerprint of the old hash. API tokens are not sessions and stay.
type adminPasswordCommand struct{}

func (adminPasswordCommand) Name() string { return "cms:admin:password" }
func (adminPasswordCommand) Description() string {
	return "Set a new password for an existing user and sign them out everywhere"
}
func (adminPasswordCommand) Arguments() []laravel.Argument { return emailArgument() }

func (adminPasswordCommand) Run(ctx context.Context, out *console.Console) error {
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
	plain, err := out.Secret(ctx, "New password", console.Default(""),
		console.Hint("Leave empty to generate one"),
		console.Validate(func(answer string) error {
			if answer != "" && tooShort(answer) {
				return errors.New(passwordTooShort)
			}

			return nil
		}))
	if err != nil {
		return err
	}
	generated := plain == ""
	if generated {
		plain = str.Password(20)
	}
	hashed, err := hash.Make(ctx, plain)
	if err != nil {
		return err
	}
	if _, err := db.Table(c.cfg.UsersTable).WhereEq("id", userID).Update(ctx, db.Values{"password": hashed, "updated_at": now(ctx)}); err != nil {
		return err
	}
	if generated {
		out.Info("Generated password: " + plain)
	}
	out.Info("Changed the password of " + email + " and signed them out of every session.")

	return nil
}
