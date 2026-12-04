package cms

import (
	"context"
	"fmt"
	"reflect"
	"strconv"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/model"
)

/* The cms writes its rows through laravel-go models, so a host hears
model.Created, model.Updated and model.Deleted of them, as a Laravel host
hears eloquent events. A page publish is an Updated[PageRow] whose
Changed("status") moves to "published"; a trash or a restore is one whose
Changed("deleted_at") is set (PHP: PageObserver's PageSaved, PagePublished
and friends). Bulk writes (a batch lead status, slugs, page references,
counters) fire none, as a Laravel mass update. */

// TableName is the model's table.
func (PageRow) TableName() string { return tablePages }

// createRow inserts a T of values through the model and returns its id.
func createRow[T any](ctx context.Context, values db.Values) (int64, error) {
	row, err := rowOf[T](values)
	if err != nil {
		return 0, err
	}
	if err := model.Create(ctx, &row); err != nil {
		return 0, err
	}

	return reflect.ValueOf(row).FieldByName("ID").Int(), nil
}

// updateRow writes values to the T of id through the model, the row locked
// while check (nil for none) looks at it; false when the row is gone or check
// refuses it.
func updateRow[T any](ctx context.Context, id int64, values db.Values, check func(*T) bool) (bool, error) {
	written := false
	err := db.Transaction(ctx, func(ctx context.Context) error {
		rows, err := model.Query[T]().WhereEq("id", id).LockForUpdate().Get(ctx)
		if err != nil || len(rows) == 0 || (check != nil && !check(&rows[0])) {
			return err
		}
		written = true

		return model.Update(ctx, &rows[0], values)
	})

	return written, err
}

// deleteRow removes the T of id through the model; false when the row is gone
// or check (nil for none) refuses it.
func deleteRow[T any](ctx context.Context, id int64, check func(*T) bool) (bool, error) {
	rows, err := model.Query[T]().WhereEq("id", id).Get(ctx)
	if err != nil || len(rows) == 0 || (check != nil && !check(&rows[0])) {
		return false, err
	}

	return true, model.Delete(ctx, &rows[0])
}

// createPage inserts a page row of values.
func (store) createPage(ctx context.Context, values db.Values) (int64, error) {
	return createRow[PageRow](ctx, values)
}

// updatePageRow writes values to page id; 0 when the row is gone.
func (s store) updatePageRow(ctx context.Context, id int64, values db.Values) (int64, error) {
	ok, err := updateRow[PageRow](ctx, id, values, nil)
	if !ok || err != nil {
		return 0, err
	}

	return 1, nil
}

// updatePageAt writes values to page id; false when the row is gone or moved
// past expectedLock (-1 for none).
func (store) updatePageAt(ctx context.Context, id int64, values db.Values, expectedLock int64) (bool, error) {
	return updateRow(ctx, id, values, func(p *PageRow) bool { return expectedLock < 0 || p.LockVersion == expectedLock })
}

// deletePageRow removes page id.
func (store) deletePageRow(ctx context.Context, id int64) error {
	_, err := deleteRow[PageRow](ctx, id, nil)

	return err
}

// rowOf is a T with each of values set on the field of its column: a value
// converts to the field's type (a string into *string, a time into
// *time.Time, a user id number into a string), nil leaves the zero value.
func rowOf[T any](values db.Values) (T, error) {
	var row T
	v := reflect.ValueOf(&row).Elem()
	fields := map[string][]int{}
	for _, f := range db.Fields(v.Type()) {
		fields[f.Column] = f.Index
	}
	for column, value := range values {
		index, ok := fields[column]
		if !ok {
			return row, fmt.Errorf("%T has no column %q", row, column)
		}
		if err := setField(v.FieldByIndex(index), value); err != nil {
			return row, fmt.Errorf("%T.%s: %w", row, column, err)
		}
	}

	return row, nil
}

func setField(field reflect.Value, value any) error {
	if value == nil {
		return nil
	}
	in := reflect.ValueOf(value)
	if in.Kind() == reflect.Pointer {
		if in.IsNil() {
			return nil
		}
		in = in.Elem()
	}
	target := field
	if field.Kind() == reflect.Pointer {
		target = reflect.New(field.Type().Elem()).Elem()
	}
	switch {
	case target.Kind() == reflect.String && in.CanInt():
		target.SetString(strconv.FormatInt(in.Int(), 10))
	case target.Kind() == reflect.String && in.CanUint():
		target.SetString(strconv.FormatUint(in.Uint(), 10))
	case in.Type().ConvertibleTo(target.Type()) && (target.Kind() != reflect.String || in.Kind() == reflect.String):
		target.Set(in.Convert(target.Type()))
	default:
		return fmt.Errorf("cannot hold %T", value)
	}
	if field.Kind() == reflect.Pointer {
		field.Set(target.Addr())
	}

	return nil
}

// ProfileRow is a tbtop_user_profiles row: a host user's cms admin access
// (created on grant, deleted on revoke) and admin preferences.
type ProfileRow struct {
	ID int64 `db:"id"`
	// UserID is the host user's key.
	UserID        string     `db:"user_id"`
	IsOwner       bool       `db:"is_owner"`
	Locale        *string    `db:"locale"`
	AvatarMediaID *string    `db:"avatar_media_id"`
	DisplayName   *string    `db:"display_name"`
	CreatedAt     *time.Time `db:"created_at"`
	UpdatedAt     *time.Time `db:"updated_at"`
}

// TableName is the model's table.
func (ProfileRow) TableName() string { return tableProfiles }

// SettingRow is a tbtop_settings row: one key of a settings group, its value
// JSON-encoded (a secret's sealed).
type SettingRow struct {
	ID        int64      `db:"id"`
	Key       string     `db:"key"`
	Value     *string    `db:"value"`
	CreatedAt *time.Time `db:"created_at"`
	UpdatedAt *time.Time `db:"updated_at"`
}

// TableName is the model's table.
func (SettingRow) TableName() string { return tableSettings }

// NotificationLogRow is a tbtop_notification_log row: one delivery of a
// notification, created pending and updated to sent or failed.
type NotificationLogRow struct {
	ID        int64      `db:"id"`
	Type      string     `db:"type"`
	Channel   string     `db:"channel"`
	Audience  string     `db:"audience"`
	Recipient string     `db:"recipient"`
	Locale    string     `db:"locale"`
	Status    string     `db:"status"`
	Error     *string    `db:"error"`
	SentAt    *time.Time `db:"sent_at"`
	CreatedAt *time.Time `db:"created_at"`
	UpdatedAt *time.Time `db:"updated_at"`
}

// TableName is the model's table.
func (NotificationLogRow) TableName() string { return tableNotifyLog }
