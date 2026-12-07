package cms

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"slices"

	"go.laravel.com/auth"
	"go.laravel.com/db"

	"github.com/DiVotek/tbtop-cms/go/activitylog"
)

/* The audit log: who changed which cms record, written through the cms's own
go/activitylog package. The cms writes with db.Table, so no model event fires:
each admin write snapshots the record before and after and logs the diff of its
audited columns. Only a signed-in user's writes are logged, in the log
"tbtop-cms", described tbtop-cms.audit.events.{event}. properties carry
subject_label, changed_fields and context; a marker column (a page's body,
content, fields, seo) is named in changed_fields but its values are left out,
and a block column (a layout's content) is summed up as {count, kinds}. */

// auditLog is the log name of every cms entry.
const auditLog = "tbtop-cms"

// auditKind is an audited record type.
type auditKind struct {
	// typ is the subject_type the entries carry.
	typ string
	// fields are the audited columns, in the order changed_fields lists them.
	fields []string
	// markers are named in changed_fields, their values left out.
	markers []string
	// blocks are summed up as {count, kinds}.
	blocks []string
	// load reads the record (a trashed one too) as column => value; nil when gone.
	load func(ctx context.Context, id any) (map[string]any, error)
	// label names the record in the log.
	label func(row map[string]any, id any, locale string) string
}

// auditUserKey carries the user an API token acts as.
type auditUserKey struct{}

// acting is the user a token acts as and the channel it came through.
type acting struct{ userID, via string }

// actingAs makes ctx's writes logged as userID's, made via the channel (api).
func actingAs(ctx context.Context, userID, via string) context.Context {
	return context.WithValue(ctx, auditUserKey{}, acting{userID, via})
}

// auditUser is who ctx's writes are logged as: the signed-in user, else the
// user an API token acts as; "" for nobody.
func auditUser(ctx context.Context) string {
	if id := auth.ID(ctx); id != "" {
		return id
	}
	a, _ := ctx.Value(auditUserKey{}).(acting)

	return a.userID
}

// auditVia is the channel a token's write came through ("api"); "" for the admin.
func auditVia(ctx context.Context) string {
	a, _ := ctx.Value(auditUserKey{}).(acting)

	return a.via
}

// auditProps are an entry's properties, with via when a token wrote it.
func auditProps(ctx context.Context, props map[string]any) map[string]any {
	if via := auditVia(ctx); via != "" {
		props["via"] = via
	}

	return props
}

// auditing reports whether ctx's writes are logged: a signed-in user's.
func auditing(ctx context.Context) bool { return auditUser(ctx) != "" }

// audited runs write on the record id of kind and logs event with the diff
// of its audited columns; "" picks created, updated or deleted from whether
// the record was there before and after. An update that changed no audited
// column logs nothing.
func audited(ctx context.Context, kind *auditKind, id any, event string, context map[string]any, write func() error) error {
	if !auditing(ctx) {
		return write()
	}
	before, err := kind.load(ctx, id)
	if err != nil {
		return err
	}
	if err := write(); err != nil {
		return err
	}
	after, err := kind.load(ctx, id)
	if err != nil {
		return err
	}

	return auditChange(ctx, kind, id, event, before, after, context)
}

// auditCreated logs a record the caller has just inserted.
func auditCreated(ctx context.Context, kind *auditKind, id any, event string, context map[string]any) error {
	if !auditing(ctx) {
		return nil
	}
	after, err := kind.load(ctx, id)
	if err != nil {
		return err
	}

	return auditChange(ctx, kind, id, event, nil, after, context)
}

// auditChange logs event on the record id from its before and after rows
// (nil for a record that was not there).
func auditChange(ctx context.Context, kind *auditKind, id any, event string, before, after map[string]any, context map[string]any) error {
	if event == "" {
		event = map[bool]string{true: "created", false: "updated"}[before == nil]
		if after == nil {
			event = "deleted"
		}
	}
	old, attrs := map[string]any{}, map[string]any{}
	var changed []string
	for _, f := range kind.fields {
		b, inB := before[f]
		a, inA := after[f]
		switch {
		case before == nil:
			attrs[f] = a
		case after == nil || event == "deleted":
			attrs[f] = b
		case !sameValue(b, a) && inB && inA:
			old[f], attrs[f] = b, a
		default:
			continue
		}
		changed = append(changed, f)
	}
	if event == "updated" && len(old) == 0 {
		return nil
	}
	if before == nil || event == "deleted" {
		old = nil
	}
	ctxProps := map[string]any{}
	for _, f := range kind.blocks {
		ob, okB := old[f]
		na, okA := attrs[f]
		if okB && okA {
			ctxProps[f+"_order_changed"] = !slices.Equal(blockIDs(ob), blockIDs(na))
		}
		if okB {
			old[f] = blockSummary(ob)
		}
		if okA {
			attrs[f] = blockSummary(na)
		}
	}
	for _, f := range kind.markers {
		delete(old, f)
		delete(attrs, f)
	}
	maps.Copy(ctxProps, context)
	row := after
	if row == nil {
		row = before
	}
	label := kind.label(row, id, auditLocale(ctx))
	if changed == nil {
		changed = []string{}
	}

	if after == nil {
		old = nil
	}

	return activitylog.Log(ctx, event).In(auditLog).Description("tbtop-cms.audit.events."+event).
		On(kind.typ, id).By("user", auditUser(ctx)).Changes(old, attrs).
		WithAll(auditProps(ctx, map[string]any{"subject_label": label, "changed_fields": changed, "context": ctxProps})).Save()
}

// auditEvent logs event on a record with no diff (a password change, a
// delivery retry); anonymous logs it with nobody signed in too.
func auditEvent(ctx context.Context, typ string, id any, event, label string, changes, context map[string]any, anonymous bool) error {
	if !auditing(ctx) && !anonymous {
		return nil
	}
	var old, attrs map[string]any
	if o, ok := changes["old"].(map[string]any); ok {
		old = o
	}
	if a, ok := changes["attributes"].(map[string]any); ok {
		attrs = a
	}
	changed := []string{}
	for _, m := range []map[string]any{attrs, old} {
		for _, k := range slices.Sorted(maps.Keys(m)) {
			if !slices.Contains(changed, k) {
				changed = append(changed, k)
			}
		}
	}
	if context == nil {
		context = map[string]any{}
	}
	entry := activitylog.Log(ctx, event).In(auditLog).Description("tbtop-cms.audit.events."+event).On(typ, id).
		WithAll(auditProps(ctx, map[string]any{"subject_label": label, "changed_fields": changed, "context": context}))
	if old != nil || attrs != nil {
		entry = entry.Changes(old, attrs)
	}
	if auditing(ctx) {
		entry = entry.By("user", auditUser(ctx))
	} else {
		entry = entry.Anonymous()
	}

	return entry.Save()
}

// auditBatch runs fn with one batch id for every entry it logs.
func auditBatch(ctx context.Context, fn func(ctx context.Context) error) error {
	return activitylog.Batch(ctx, fn)
}

// sameValue compares two column values as their JSON.
func sameValue(a, b any) bool {
	if blank(a) && blank(b) {
		return true
	}
	ja, errA := json.Marshal(a)
	jb, errB := json.Marshal(b)

	return errA == nil && errB == nil && string(ja) == string(jb)
}

// blank is no value: nil, "", an empty list, or an object of blank values
// (an editor saves an empty translation or SEO block where the row held NULL).
func blank(v any) bool {
	switch value := v.(type) {
	case nil:
		return true
	case string:
		return value == ""
	case map[string]any:
		for _, item := range value {
			if !blank(item) {
				return false
			}
		}

		return true
	case []any:
		return len(value) == 0
	}

	return false
}

// blockSummary is a block list's count and distinct kinds.
func blockSummary(content any) map[string]any {
	kinds := []string{}
	count := 0
	for _, b := range asList(content) {
		m, ok := b.(map[string]any)
		if !ok {
			continue
		}
		count++
		if k := asString(m["kind"]); k != "" && !slices.Contains(kinds, k) {
			kinds = append(kinds, k)
		}
	}

	return map[string]any{"count": count, "kinds": kinds}
}

func blockIDs(content any) []string {
	var out []string
	for _, b := range asList(content) {
		m, _ := b.(map[string]any)
		out = append(out, asString(m["id"]))
	}

	return out
}

// rowMap is a scanned row struct as column => value, its JSON columns
// (the Raw* text ones named in jsonColumns) decoded.
func rowMap(row any, jsonColumns ...string) map[string]any {
	out := map[string]any{}
	v := reflectValue(row)
	for _, f := range db.Fields(v.Type()) {
		value := v.FieldByIndex(f.Index).Interface()
		if slices.Contains(jsonColumns, f.Column) {
			switch s := value.(type) {
			case *string:
				value = decodeJSON(s)
			case string:
				value = decodeJSON(&s)
			}
		}
		out[f.Column] = derefAny(value)
	}

	return out
}

// loadRow reads one row of table by key into T and maps it.
func loadRow[T any](table, key string, jsonColumns ...string) func(ctx context.Context, id any) (map[string]any, error) {
	return func(ctx context.Context, id any) (map[string]any, error) {
		rows, err := db.Table(table).WhereEq(key, id).Limit(1).Get[T](ctx)
		if err != nil || len(rows) == 0 {
			return nil, err
		}

		return rowMap(rows[0], jsonColumns...), nil
	}
}

// labelOr is row[column] as text, else fallback with the id.
func labelOr(column, fallback string) func(row map[string]any, id any, _ string) string {
	return func(row map[string]any, id any, _ string) string {
		if s := asString(row[column]); s != "" {
			return s
		}

		return fmt.Sprintf(fallback, id)
	}
}

// auditLocale is the default language, the one a translatable label is read in.
func auditLocale(ctx context.Context) string {
	langs, err := liveLanguages(ctx)
	if err != nil {
		return ""
	}
	for _, l := range langs {
		if l.IsDefault {
			return l.Locale
		}
	}

	return ""
}
