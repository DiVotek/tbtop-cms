package cms

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"strconv"
	"strings"
	"time"

	laravel "go.laravel.com"
	"go.laravel.com/console"
	"go.laravel.com/db"
	"go.laravel.com/str"
)

/* API tokens over personal_access_tokens, as Laravel Sanctum keeps them: the
bearer is {id}|{plain} and the row holds the sha256 of the plain part, as
Sanctum does. */

// tokenRow is a personal_access_tokens row.
type tokenRow struct {
	ID            int64      `db:"id"`
	TokenableType string     `db:"tokenable_type"`
	TokenableID   int64      `db:"tokenable_id"`
	Name          string     `db:"name"`
	Token         string     `db:"token"`
	RawAbilities  *string    `db:"abilities"`
	ExpiresAt     *time.Time `db:"expires_at"`
}

func (r tokenRow) abilities() []string {
	var out []string
	if r.RawAbilities != nil {
		_ = json.Unmarshal([]byte(*r.RawAbilities), &out)
	}

	return out
}

// apiToken is a token that checked out: its row, its user and its access.
type apiToken struct {
	row    tokenRow
	userID string
	access TokenAccess
}

func sha256Hex(text string) string {
	sum := sha256.Sum256([]byte(text))

	return hex.EncodeToString(sum[:])
}

// randomHex is n random bytes as hex (crypto/rand.Read never fails).
func randomHex(n int) string {
	raw := make([]byte, n)
	_, _ = rand.Read(raw)

	return hex.EncodeToString(raw)
}

// apiToken is the token a bearer names, if it exists, belongs to the host's
// user model, matches and has not expired; it stamps last_used_at. A token of
// another model (a customer's, say) never stands for the user with its id, as
// Sanctum's guard checks the tokenable is the provider's model.
func (c *CMS) apiToken(ctx context.Context, bearer string) (*apiToken, error) {
	return c.lookupToken(ctx, bearer, true)
}

// lookupToken is the token bearer names; touch stamps its last use.
func (c *CMS) lookupToken(ctx context.Context, bearer string, touch bool) (*apiToken, error) {
	rawID, plain, ok := strings.Cut(bearer, "|")
	id, err := strconv.ParseInt(rawID, 10, 64)
	if !ok || err != nil {
		return nil, nil
	}
	rows, err := db.Table(tableTokens).WhereEq("id", id).WhereEq("tokenable_type", c.cfg.API.TokenableType).Limit(1).Get[tokenRow](ctx)
	if err != nil || len(rows) == 0 {
		return nil, err
	}
	row := rows[0]
	at := now(ctx)
	if subtle.ConstantTimeCompare([]byte(row.Token), []byte(sha256Hex(plain))) != 1 || (row.ExpiresAt != nil && !row.ExpiresAt.After(at)) {
		return nil, nil
	}
	if !touch {
		return &apiToken{row: row, userID: strconv.FormatInt(row.TokenableID, 10), access: accessOf(row.abilities())}, nil
	}
	if _, err := db.Table(tableTokens).WhereEq("id", id).Update(ctx, db.Values{"last_used_at": at, "updated_at": at}); err != nil {
		return nil, err
	}
	return &apiToken{row: row, userID: strconv.FormatInt(row.TokenableID, 10), access: accessOf(row.abilities())}, nil
}

// IssueAPIToken issues a token named name for the host user userID with
// access; it returns the bearer, shown once. The user must be a CMS admin when
// the token is used. The token reaches every section the API covers (pages,
// settings, layouts, shared blocks, collections, redirects, media) whatever
// Config.Roles grants the user in the admin: section abilities are not checked
// there yet. more are extra abilities: [TokenSubmissions] opens the form
// submissions inbox, which no token reaches without it.
func (c *CMS) IssueAPIToken(ctx context.Context, userID int64, name string, access TokenAccess, more ...string) (string, error) {
	plain := str.Random(40)
	abilities, err := json.Marshal(append(access.Abilities(), more...))
	if err != nil {
		return "", err
	}
	at := now(ctx)
	id, err := db.Table(tableTokens).InsertGetID(ctx, db.Values{
		"tokenable_type": c.cfg.API.TokenableType, "tokenable_id": userID, "name": name,
		"token": sha256Hex(plain), "abilities": string(abilities), "created_at": at, "updated_at": at,
	})
	if err != nil {
		return "", err
	}

	return fmt.Sprintf("%d|%s", id, plain), nil
}

// apiTokenCommand is cms:api-token: a token that reads, or reads and writes,
// all a CMS admin sees.
type apiTokenCommand struct {
	read, submissions bool
	name              string
}

func (*apiTokenCommand) Name() string { return "cms:api-token" }
func (*apiTokenCommand) Description() string {
	return "Issue an API token for a CMS admin: read and write, or read only with --read"
}
func (*apiTokenCommand) Arguments() []laravel.Argument {
	return []laravel.Argument{{Name: "USER", Description: "The email of a CMS admin", Required: true}}
}

func (cmd *apiTokenCommand) Flags(flags *flag.FlagSet) {
	flags.BoolVar(&cmd.read, "read", false, "Read only: the token calls only the GET routes")
	flags.StringVar(&cmd.name, "name", "cms-api", "The token's `name`")
	flags.BoolVar(&cmd.submissions, "submissions", false, "Also open the form submissions inbox (visitors' personal data)")
}

func (cmd *apiTokenCommand) Run(ctx context.Context, out *console.Console) error {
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
	if ok, err := c.IsAdmin(ctx, userID); err != nil || !ok {
		if err == nil {
			out.Error(email + " has no CMS admin access. Grant it with cms:admin:grant first.")
			err = console.Exit(1)
		}

		return err
	}
	access := AccessWrite
	if cmd.read {
		access = AccessRead
	}
	id, _ := strconv.ParseInt(userID, 10, 64)
	var more []string
	if cmd.submissions {
		more = append(more, TokenSubmissions)
	}
	bearer, err := c.IssueAPIToken(ctx, id, cmd.name, access, more...)
	if err != nil {
		return err
	}
	if !c.cfg.API.Enabled {
		out.Warn("The API is off. Set Config.API.Enabled for the token to work.")
	}
	out.Info(fmt.Sprintf("Token for %s: %s", email, string(access)))
	out.Line("It is shown only once:")
	out.Line(bearer)

	return nil
}
