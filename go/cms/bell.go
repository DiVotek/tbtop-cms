package cms

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/DiVotek/tbtop/packages/go/admin"
	"go.laravel.com/auth"
	"go.laravel.com/db"
)

// BellStore is the admin header's bell over tbtop_bell_notifications: what
// BellChannel writes, the panel reads. A user sees their own entries and the
// panel-wide ones. site.Admin(panel) sets it when the panel has no bell.
type BellStore struct{}

var _ admin.NotificationStore = BellStore{}

type bellRow struct {
	ID        string     `db:"id"`
	Title     string     `db:"title"`
	Body      *string    `db:"body"`
	Actions   *string    `db:"actions"`
	ReadAt    *time.Time `db:"read_at"`
	CreatedAt time.Time  `db:"created_at"`
}

// bellKey is the signed-in user; the panel's user value is the host's own type.
func bellKey(ctx context.Context, user any) string {
	if id := auth.ID(ctx); id != "" {
		return id
	}
	if s, ok := user.(string); ok {
		return s
	}

	return ""
}

// seen are the entries user sees: theirs and the panel-wide ones.
func seen(ctx context.Context, user any) *db.Query {
	key := bellKey(ctx, user)

	return db.Table(tableBell).WhereGroup(func(q *db.Query) *db.Query {
		return q.WhereNull("user_id").OrWhereEq("user_id", key)
	})
}

func (BellStore) List(ctx context.Context, user any, limit int) ([]admin.StoredNotification, error) {
	rows, err := seen(ctx, user).OrderByDesc("created_at").OrderByDesc("id").Limit(limit).Get[bellRow](ctx)
	if err != nil {
		return nil, err
	}
	out := make([]admin.StoredNotification, len(rows))
	for i, r := range rows {
		data := map[string]any{"title": r.Title}
		if r.Body != nil && *r.Body != "" {
			data["body"] = *r.Body
		}
		var actions []any
		if r.Actions != nil {
			_ = json.Unmarshal([]byte(*r.Actions), &actions)
		}
		if len(actions) > 0 {
			data["actions"] = actions
		}
		out[i] = admin.StoredNotification{ID: r.ID, Data: data, ReadAt: r.ReadAt, CreatedAt: r.CreatedAt}
	}

	return out, nil
}

func (BellStore) UnreadCount(ctx context.Context, user any) (int, error) {
	return seen(ctx, user).WhereNull("read_at").Count(ctx)
}

func (BellStore) MarkRead(ctx context.Context, user any, id string) (bool, error) {
	n, err := seen(ctx, user).WhereEq("id", id).Update(ctx, db.Values{"read_at": now(ctx), "updated_at": now(ctx)})

	return n > 0, err
}

func (BellStore) Delete(ctx context.Context, user any, id string) (bool, error) {
	n, err := seen(ctx, user).WhereEq("id", id).Delete(ctx)

	return n > 0, err
}

func (BellStore) DeleteAll(ctx context.Context, user any) error {
	_, err := seen(ctx, user).Delete(ctx)

	return err
}

// Send puts one entry in each user's bell; users are user ids.
func (s BellStore) Send(ctx context.Context, users []any, data admin.NotificationData) error {
	for _, user := range users {
		if err := (store{}).pushBell(ctx, fmt.Sprint(user), data.Title, data.Body, data.Actions); err != nil {
			return err
		}
	}

	return nil
}
