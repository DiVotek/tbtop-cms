package cms

import (
	"context"
	"fmt"
	"reflect"
	"strconv"

	"go.laravel.com/db"
	"go.laravel.com/model"
)

/* Every write of a tbtop_pages row goes through the PageRow model, so a host
hears model.Created, model.Updated and model.Deleted of cms.PageRow (PHP: the
Page model's eloquent events, which PageObserver turns into PageSaved,
PagePublished and friends). A publish is an Updated whose Changed("status")
moves to "published"; a trash or a restore is one whose Changed("deleted_at")
is set. */

// TableName is the model's table.
func (PageRow) TableName() string { return tablePages }

// createPage inserts a page row of values through the model.
func (store) createPage(ctx context.Context, values db.Values) (int64, error) {
	row, err := rowOf[PageRow](values)
	if err != nil {
		return 0, err
	}
	if err := model.Create(ctx, &row); err != nil {
		return 0, err
	}

	return row.ID, nil
}

// updatePageRow writes values to page id through the model; 0 when the row
// is gone.
func (s store) updatePageRow(ctx context.Context, id int64, values db.Values) (int64, error) {
	ok, err := s.updatePageAt(ctx, id, values, -1)
	if !ok || err != nil {
		return 0, err
	}

	return 1, nil
}

// updatePageAt writes values to page id through the model, the row locked
// while it checks expectedLock (-1 for none); false when the row is gone or
// moved past expectedLock.
func (store) updatePageAt(ctx context.Context, id int64, values db.Values, expectedLock int64) (bool, error) {
	written := false
	err := db.Transaction(ctx, func(ctx context.Context) error {
		rows, err := model.Query[PageRow]().WhereEq("id", id).LockForUpdate().Get(ctx)
		if err != nil || len(rows) == 0 {
			return err
		}
		if expectedLock >= 0 && rows[0].LockVersion != expectedLock {
			return nil
		}
		written = true

		return model.Update(ctx, &rows[0], values)
	})

	return written, err
}

// deletePageRow removes page id through the model.
func (store) deletePageRow(ctx context.Context, id int64) error {
	rows, err := model.Query[PageRow]().WhereEq("id", id).Get(ctx)
	if err != nil || len(rows) == 0 {
		return err
	}

	return model.Delete(ctx, &rows[0])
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
