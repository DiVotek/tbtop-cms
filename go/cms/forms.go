package cms

import (
	"log/slog"
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/DiVotek/tbtop/packages/go/admin"
)

// BlocksKind is the wire kind of a block list field, edited in the block editor.
const BlocksKind = "blocks"

// Blocks is a block list field for a layout: cms.Blocks("banner").
func Blocks(name string) admin.Field {
	return admin.NewCustomField(BlocksKind, name)
}

// fieldInfo is what the cms reads off an admin field.
type fieldInfo struct {
	field admin.Field
	kind  string
	// resolver is the field type key: the cmsField option, else the wire kind.
	resolver     string
	marked       bool
	name         string
	translatable bool
	multiple     bool
	single       bool
	children     []admin.Field
}

func infoOf(field admin.Field, parentTranslatable bool) fieldInfo {
	marker, _ := access(field).Option(FieldMarker).(string)
	info := fieldInfo{
		field:        field,
		kind:         field.FieldKind(),
		resolver:     field.FieldKind(),
		marked:       marker != "",
		name:         field.FieldName(),
		translatable: access(field).IsTranslatable(),
		multiple:     access(field).Option("multiple") == true,
		single:       access(field).Option("single") == true,
	}
	if marker != "" {
		info.resolver = marker
	}
	info.children = childFields(field)
	// A translatable repeater makes its row fields translatable.
	if len(info.children) == 0 && parentTranslatable {
		info.translatable = true
	}

	return info
}

// translatableFlag reads a container field's own translatable flag, which
// IsTranslatable leaves out (it cascades to the rows).
func translatableFlag(field admin.Field) bool {
	type flagged interface{ TranslatableFlag() bool }
	if f, ok := field.(flagged); ok {
		return f.TranslatableFlag()
	}

	return false
}

// childFields are a container field's sub-fields (a repeater's row fields),
// layout walked through.
func childFields(field admin.Field) []admin.Field {
	var nodes []any
	for _, key := range []string{"fields", "children"} {
		nodes = append(nodes, anyList(access(field).Option(key))...)
	}
	if len(nodes) == 0 {
		return nil
	}

	return admin.SubmittedFields(nodes)
}

func anyList(v any) []any {
	switch list := v.(type) {
	case []any:
		return list
	case []admin.Field:
		out := make([]any, len(list))
		for i, f := range list {
			out[i] = f
		}

		return out
	}

	return nil
}

// formFields are the fields a form's nodes submit, in order.
func formFields(nodes []admin.Node) []admin.Field { return admin.SubmittedFields(nodeList(nodes)) }

// nodeList is nodes as the admin's tree walkers take them.
func nodeList(nodes []admin.Node) []any {
	out := make([]any, len(nodes))
	for i, n := range nodes {
		out[i] = n
	}

	return out
}

// translatablePaths are the dotted paths of translatable fields, repeater
// rows included (items.question).
func translatablePaths(nodes []admin.Node) []string {
	out := []string{}
	collectPaths(formFields(nodes), "", false, &out)

	return out
}

func collectPaths(fields []admin.Field, prefix string, parentTranslatable bool, out *[]string) {
	for _, field := range fields {
		info := infoOf(field, parentTranslatable)
		path := info.name
		if prefix != "" {
			path = prefix + "." + info.name
		}
		if info.translatable {
			*out = append(*out, path)
		}
		collectPaths(info.children, path, parentTranslatable || translatableFlag(field), out)
	}
}

// resolveForm resolves every field of nodes from input by its kind. A port of
// PHP FormResolver: input is untrusted editor data already in the page's
// locale; every rule checks the value's type and yields null (or an empty
// list) instead of passing junk through.
func resolveForm(rc *ResolveContext, nodes []admin.Node, input map[string]any) map[string]any {
	return resolveFields(rc, formFields(nodes), input)
}

// resolveFields resolves each field; those that may load (a field type, a
// repeater, a block list) resolve concurrently, so their loads share a wave.
func resolveFields(rc *ResolveContext, fields []admin.Field, input map[string]any) map[string]any {
	out := make(map[string]any, len(fields))
	var loading []fieldInfo
	for _, field := range fields {
		info := infoOf(field, false)
		if _, typed := rc.site.fieldTypes[info.resolver]; typed || info.kind == "repeater" || info.kind == BlocksKind {
			loading = append(loading, info)

			continue
		}
		out[info.name] = resolveField(rc, info, input[info.name])
	}
	values := make([]any, len(loading))
	rc.parallel(len(loading), func(rc *ResolveContext, i int) {
		values[i] = resolveField(rc, loading[i], input[loading[i].name])
	})
	for i, info := range loading {
		out[info.name] = values[i]
	}

	return out
}

func resolveField(rc *ResolveContext, info fieldInfo, value any) any {
	switch info.kind {
	case BlocksKind:
		return resolvedBlockList(rc.resolveBlockList(asList(value)))
	case "repeater":
		return repeaterRows(rc, info.children, value)
	}
	if t, ok := rc.site.fieldTypes[info.resolver]; ok {
		return resolveFieldType(t, rc, value, info.field)
	}
	if info.marked || !isBuiltInKind(info) {
		slog.WarnContext(rc, "cms.field_kind_unknown", "kind", info.resolver, "field", info.name)

		return nil
	}

	return scalarRule(info, value)
}

func asList(value any) []any {
	list, _ := value.([]any)

	return list
}

// repeaterRows are a repeater's rows, each resolved by the item fields; blank
// rows are dropped.
func repeaterRows(rc *ResolveContext, children []admin.Field, value any) []any {
	var rows []map[string]any
	for _, item := range orderedValues(value) {
		if row, ok := item.(map[string]any); ok {
			rows = append(rows, row)
		}
	}
	resolved := make([]map[string]any, len(rows))
	rc.parallel(len(rows), func(rc *ResolveContext, i int) {
		resolved[i] = resolveFields(rc, children, rows[i])
	})
	out := []any{}
	for _, row := range resolved {
		if row != nil && !rowIsEmpty(row) {
			out = append(out, row)
		}
	}

	return out
}

func rowIsEmpty(row map[string]any) bool {
	for _, v := range row {
		if !isEmptyValue(v) {
			return false
		}
	}

	return true
}

// isEmptyValue is a value a blank repeater row holds; a daterange resolves to
// all-null keys, not null.
func isEmptyValue(value any) bool {
	switch v := value.(type) {
	case nil:
		return true
	case bool:
		return !v
	case []any:
		return len(v) == 0
	case map[string]any:
		for _, x := range v {
			if x != nil {
				return false
			}
		}

		return true
	}

	return false
}

var builtInKinds = []string{
	"text", "textarea", "password", "otp", "number", "slider", "date", "datetime", "time", "daterange",
	"boolean", "checkbox", "checkboxlist", "radio", "togglebuttons", "select", "tags", "colorpicker",
	"keyvalue", "slug", "upload", "relation", "media", "collection",
}

func isBuiltInKind(info fieldInfo) bool {
	return len(info.children) > 0 || slices.Contains(builtInKinds, info.kind)
}

func scalarRule(info fieldInfo, value any) any {
	if len(info.children) > 0 {
		return value
	}
	switch info.kind {
	case "number", "slider":
		return numberRule(value)
	case "boolean", "checkbox":
		return filterBool(value)
	case "daterange":
		m := asMap(value)
		part := func(k string) any { return blankToNull(strings.TrimSpace(asString(m[k]))) }

		return map[string]any{"from": part("from"), "to": part("to")}
	case "checkboxlist", "tags":
		return stringList(value)
	case "select", "togglebuttons", "upload":
		if info.multiple {
			return stringList(value)
		}
	case "keyvalue":
		out := map[string]any{}
		for k, v := range asMap(value) {
			if s, ok := PHPString(v); ok {
				out[k] = s
			}
		}

		return out
	}
	s, ok := PHPString(value)
	if !ok {
		return nil
	}

	return blankToNull(strings.TrimSpace(s))
}

func blankToNull(s string) any {
	if s == "" {
		return nil
	}

	return s
}

func numberRule(value any) any {
	switch v := value.(type) {
	case float64:
		return v
	case string:
		t := strings.TrimSpace(v)
		if n, err := strconv.ParseInt(t, 10, 64); err == nil {
			return float64(n)
		}
		if f, err := strconv.ParseFloat(t, 64); err == nil && !math.IsInf(f, 0) && !math.IsNaN(f) {
			return f
		}
	}

	return nil
}

// filterBool is PHP filter_var($v, FILTER_VALIDATE_BOOLEAN).
func filterBool(value any) bool {
	switch v := value.(type) {
	case bool:
		return v
	case float64:
		return v == 1
	case string:
		switch strings.ToLower(strings.TrimSpace(v)) {
		case "1", "true", "on", "yes":
			return true
		}
	}

	return false
}

func stringList(value any) []any {
	out := []any{}
	for _, item := range orderedValues(value) {
		if s, ok := PHPString(item); ok {
			if s = strings.TrimSpace(s); s != "" {
				out = append(out, s)
			}
		}
	}

	return out
}

// allPaths are the dotted paths of every field, in form order.
func allPaths(nodes []admin.Node) []string {
	out := []string{}
	var walk func(fields []admin.Field, prefix string)
	walk = func(fields []admin.Field, prefix string) {
		for _, field := range fields {
			path := field.FieldName()
			if prefix != "" {
				path = prefix + "." + path
			}
			out = append(out, path)
			walk(childFields(field), path)
		}
	}
	walk(formFields(nodes), "")

	return out
}
