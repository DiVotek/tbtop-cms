package cms

import (
	"context"
	"encoding/json"
	"strings"

	"go.laravel.com/db"
	"go.laravel.com/schema"

	"github.com/DiVotek/tbtop-cms/go/cms/richtext"
)

// repairRichtextStates completes the rich text the API and MCP wrote as HTML
// before richtext.FromHTML filled in Lexical's fields: the admin editor
// refused those values. Rows are rewritten in place, timestamps and lock
// versions untouched.
func repairRichtextStates(ctx context.Context) error {
	columns := []struct {
		table   string
		columns []string
	}{
		{tablePages, []string{"content", "starter_blocks", "fields", "body"}},
		{tableLayouts, []string{"content", "data"}},
		{tableSettings, []string{"value"}},
		{tableEntries, []string{"data"}},
		{tableSharedBlocks, []string{"data"}},
		{tableRevisions, []string{"payload"}},
	}
	for _, t := range columns {
		exists, err := schema.HasTable(ctx, t.table)
		if err != nil {
			return err
		}
		if !exists {
			continue
		}
		for _, column := range t.columns {
			if err := repairRichtextColumn(ctx, t.table, column); err != nil {
				return err
			}
		}
	}

	return nil
}

func repairRichtextColumn(ctx context.Context, table, column string) error {
	type row struct {
		ID    int64   `db:"id"`
		Value *string `db:"value"`
	}
	query := db.Table(table).Select("id", column+" as value").WhereLike(column, `%"root"%`, true)
	for rows, err := range query.ChunkByID[row](ctx, 200, "id") {
		if err != nil {
			return err
		}
		for _, r := range rows {
			if r.Value == nil {
				continue
			}
			// Numbers stay as written: UseNumber keeps large ids exact.
			dec := json.NewDecoder(strings.NewReader(*r.Value))
			dec.UseNumber()
			var value any
			if dec.Decode(&value) != nil || !richtext.Repair(value) {
				continue
			}
			if _, err := db.Table(table).WhereEq("id", r.ID).Update(ctx, db.Values{column: jsonColumn(value)}); err != nil {
				return err
			}
		}
	}

	return nil
}
