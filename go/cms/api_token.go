package cms

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	laravel "go.laravel.com"
	"go.laravel.com/console"
	"go.laravel.com/db"
	"go.laravel.com/str"
)

/* API tokens over personal_access_tokens, as Laravel Sanctum keeps them: the
bearer is {id}|{plain} and the row holds the sha256 of the plain part, so a
token the PHP cms issued works here and the other way round. */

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

// apiToken is a token that checked out: its row, its user and what it may reach.
type apiToken struct {
	row    tokenRow
	userID string
	scope  TokenScope
}

func sha256Hex(text string) string {
	sum := sha256.Sum256([]byte(text))

	return hex.EncodeToString(sum[:])
}

// apiToken is the token a bearer names, if it exists, belongs to the host's
// user model, matches and has not expired; it stamps last_used_at. A token of
// another model (a customer's, say) never stands for the user with its id, as
// Sanctum's guard checks the tokenable is the provider's model.
func (c *CMS) apiToken(ctx context.Context, bearer string) (*apiToken, error) {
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
	if _, err := db.Table(tableTokens).WhereEq("id", id).Update(ctx, db.Values{"last_used_at": at, "updated_at": at}); err != nil {
		return nil, err
	}
	scope := ScopeOf(row.abilities())
	if err := scope.loadTrees(ctx, c.store); err != nil {
		return nil, err
	}

	return &apiToken{row: row, userID: strconv.FormatInt(row.TokenableID, 10), scope: scope}, nil
}

// IssueAPIToken issues a token named name for the host user userID that
// reaches scope; it returns the bearer, shown once. The user must be a CMS
// admin when the token is used.
func (c *CMS) IssueAPIToken(ctx context.Context, userID int64, name string, scope TokenScope) (string, error) {
	plain := str.Random(40)
	abilities, err := json.Marshal(scope.Abilities())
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

// apiTokenCommand is cms:api-token: a token limited to the given pages,
// actions and field groups. A port of PHP ApiTokenCommand.
type apiTokenCommand struct {
	parents, pages, trees, types, actions, fields, site, name string
}

func (*apiTokenCommand) Name() string { return "cms:api-token" }
func (*apiTokenCommand) Description() string {
	return "Issue a pages-API token limited to the given pages, actions and field groups"
}
func (*apiTokenCommand) Arguments() []laravel.Argument {
	return []laravel.Argument{{Name: "USER", Description: "The email of a CMS admin", Required: true}}
}

func (cmd *apiTokenCommand) Flags(flags *flag.FlagSet) {
	flags.StringVar(&cmd.parents, "parents", "", "Comma-separated `ids` of categories: read the category, read and write its direct children")
	flags.StringVar(&cmd.pages, "pages", "", "Comma-separated `ids` of pages the token reaches alone, a system page (home) included")
	flags.StringVar(&cmd.trees, "trees", "", "Comma-separated `ids` of pages the token reaches with every descendant, system pages excluded")
	flags.StringVar(&cmd.types, "types", "article", "Comma-separated child `types` written under the parents and trees")
	flags.StringVar(&cmd.actions, "actions", "", "Comma-separated read, create, update, publish, delete, media (default: all)")
	flags.StringVar(&cmd.fields, "fields", "", "Comma-separated field groups seo, heading, text, url, type, media that may be written (default: all)")
	flags.StringVar(&cmd.site, "site", "", "Comma-separated site abilities notfound:read, notfound:write, redirects:read, redirects:write (alone, the token reaches no pages)")
	flags.StringVar(&cmd.name, "name", "cms-api", "The token's `name`")
}

func commaList(value string) []string {
	var out []string
	for _, v := range strings.Split(value, ",") {
		if v = strings.TrimSpace(v); v != "" {
			out = append(out, v)
		}
	}

	return out
}

func idList(option, value string) ([]int64, error) {
	var ids []int64
	var bad []string
	for _, v := range commaList(value) {
		n, err := strconv.ParseInt(v, 10, 64)
		if err != nil {
			bad = append(bad, v)

			continue
		}
		ids = append(ids, n)
	}
	if len(bad) > 0 {
		return nil, fmt.Errorf("These ids in --%s are not valid pages: %s.", option, strings.Join(bad, ", "))
	}

	return ids, nil
}

func caseList[T ~string](option, value string, all []T) ([]T, error) {
	var out []T
	var unknown []string
	for _, v := range commaList(value) {
		if i := slices.Index(all, T(v)); i >= 0 {
			out = append(out, all[i])
		} else {
			unknown = append(unknown, v)
		}
	}
	if len(unknown) == 0 {
		return out, nil
	}
	allowed := make([]string, len(all))
	for i, a := range all {
		allowed[i] = string(a)
	}

	return nil, fmt.Errorf("Unknown value in --%s: %s. Allowed: %s.", option, strings.Join(unknown, ", "), strings.Join(allowed, ", "))
}

func (cmd *apiTokenCommand) scope() (TokenScope, error) {
	var s TokenScope
	var err error
	if s.ParentIDs, err = idList("parents", cmd.parents); err != nil {
		return s, err
	}
	if s.PageIDs, err = idList("pages", cmd.pages); err != nil {
		return s, err
	}
	if s.TreeIDs, err = idList("trees", cmd.trees); err != nil {
		return s, err
	}
	s.ChildTypes = commaList(cmd.types)
	if s.Actions, err = caseList("actions", cmd.actions, TokenActions); err != nil {
		return s, err
	}
	if s.FieldGroups, err = caseList("fields", cmd.fields, FieldGroups); err != nil {
		return s, err
	}
	if s.Site, err = caseList("site", cmd.site, SiteAbilities); err != nil {
		return s, err
	}
	if !s.reachesAnything() {
		if len(s.Site) == 0 {
			return s, fmt.Errorf("Name the pages the token may reach with --pages, --trees or --parents.")
		}
		if len(s.Actions) > 0 {
			return s, fmt.Errorf("--actions needs pages: add --pages, --trees or --parents, or drop --actions.")
		}
		// Pages are not reached, so no pages:* ability is stored.
		s.ChildTypes = nil

		return s, nil
	}
	if len(s.Actions) == 0 {
		s.Actions = TokenActions
	}

	return s, nil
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
	scope, err := cmd.scope()
	if err != nil {
		out.Error(err.Error())

		return console.Exit(1)
	}
	if err := c.checkScope(ctx, scope); err != nil {
		out.Error(err.Error())

		return console.Exit(1)
	}
	id, _ := strconv.ParseInt(userID, 10, 64)
	bearer, err := c.IssueAPIToken(ctx, id, cmd.name, scope)
	if err != nil {
		return err
	}
	if !c.cfg.API.Enabled {
		out.Warn("The pages API is off. Set Config.API.Enabled for the token to work.")
	}
	out.Info(fmt.Sprintf("Token for %s: %s", email, strings.Join(scope.Abilities(), " ")))
	out.Line("It is shown only once:")
	out.Line(bearer)

	return nil
}

// checkScope refuses ids that name no page (--pages), no page but a system
// one (--trees) or no category (--parents), and types that are not
// registered.
func (c *CMS) checkScope(ctx context.Context, s TokenScope) error {
	if err := c.checkCategories(ctx, s.ParentIDs); err != nil {
		return err
	}
	for _, option := range []struct {
		name     string
		ids      []int64
		isSystem bool
	}{{"pages", s.PageIDs, true}, {"trees", s.TreeIDs, false}} {
		pages, err := c.store.pages(ctx, option.ids)
		if err != nil {
			return err
		}
		var unknown []string
		for _, id := range option.ids {
			if !slices.ContainsFunc(pages, func(p PageRow) bool { return p.ID == id && (option.isSystem || !p.IsSystem) }) {
				unknown = append(unknown, strconv.FormatInt(id, 10))
			}
		}
		if len(unknown) > 0 {
			return fmt.Errorf("These ids in --%s are not valid pages: %s.", option.name, strings.Join(unknown, ", "))
		}
	}
	var unknown []string
	for _, t := range s.ChildTypes {
		if _, ok := c.pageTypes[t]; !ok {
			unknown = append(unknown, t)
		}
	}
	if len(unknown) > 0 {
		allowed := slices.Sorted(maps.Keys(c.pageTypes))

		return fmt.Errorf("Unknown value in --types: %s. Allowed: %s.", strings.Join(unknown, ", "), strings.Join(allowed, ", "))
	}

	return nil
}

// checkCategories refuses --parents ids that are not categories.
func (c *CMS) checkCategories(ctx context.Context, ids []int64) error {
	pages, err := c.store.pages(ctx, ids)
	if err != nil {
		return err
	}
	var wrong []string
	for _, id := range ids {
		if i := slices.IndexFunc(pages, func(p PageRow) bool { return p.ID == id && p.Type == "category" }); i < 0 {
			wrong = append(wrong, strconv.FormatInt(id, 10))
		}
	}
	if len(wrong) > 0 {
		return fmt.Errorf("These ids are not categories: %s.", strings.Join(wrong, ", "))
	}

	return nil
}
