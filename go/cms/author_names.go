package cms

import (
	"context"

	"go.laravel.com/db"
)

/* Author names for host user ids, PHP AuthorNames: the name, else the email,
else none (a deleted user, a nil id). One query for a batch of ids. */

type authorRow struct {
	ID    string  `db:"id"`
	Name  *string `db:"name"`
	Email *string `db:"email"`
}

// authorNames are the display names of ids, keyed by id; an id with no user
// (or no name and email) is left out.
func (c *CMS) authorNames(ctx context.Context, ids []string) (map[string]string, error) {
	var keys []any
	seen := map[string]bool{}
	for _, id := range ids {
		if id != "" && !seen[id] {
			seen[id] = true
			keys = append(keys, userKeyValue(id))
		}
	}
	out := map[string]string{}
	if len(keys) == 0 {
		return out, nil
	}
	rows, err := db.Table(c.cfg.UsersTable).Select("id", "name", "email").WhereIn("id", keys).Get[authorRow](ctx)
	if err != nil {
		return nil, err
	}
	for _, r := range rows {
		switch {
		case r.Name != nil && *r.Name != "":
			out[r.ID] = *r.Name
		case r.Email != nil && *r.Email != "":
			out[r.ID] = *r.Email
		}
	}

	return out, nil
}

func optionalText(s *string) string {
	if s == nil {
		return ""
	}

	return *s
}
