package cms

import (
	"fmt"
	"reflect"
	"slices"
	"strconv"
	"strings"

	"github.com/DiVotek/tbtop/packages/go/admin"
)

/* The collection field: a block field that lists a collection's entries.
The editor picks how per block (all, the latest N, those related to the page
being rendered, or by hand); it stores {mode, limit, ids}; the site gets
[{id, ...fields}] of the published ones, or one entry (or null) with Single.
A port of PHP CollectionField, CollectionValue, EntryPicker and
CollectionValueValidator. */

// PickMode is how a collection field picks its entries.
type PickMode string

// The pick modes: every entry, the latest, entries related to the page, or
// entries the editor picked by hand.
const (
	PickAll     PickMode = "all"
	PickLatest  PickMode = "latest"
	PickRelated PickMode = "related"
	PickManual  PickMode = "manual"
)

// PickModes are every mode, in the order the editor offers them.
var PickModes = []PickMode{PickAll, PickLatest, PickRelated, PickManual}

// collectionDefaultLimit is "latest N" when the editor has not set N.
const collectionDefaultLimit = 3

// collectionValueRule is the host rule that checks a stored pick.
const collectionValueRule = "collection_value"

// CollectionField is the collection field type. Put one in a form with
// [CollectionPick], which names the collection.
type CollectionField struct{}

// Kind implements [FieldType].
func (CollectionField) Kind() string { return "collection" }

// Field implements [FieldType].
func (CollectionField) Field(_ *admin.S, name string) *CollectionPicker {
	p := &CollectionPicker{}

	return admin.InitField(p, &p.FieldBase, "collection", name)
}

// CollectionPicker is a collection field, from [CollectionPick]. Its own
// setters and the admin's (Label, Required…) chain in any order.
type CollectionPicker struct {
	admin.FieldBase[*CollectionPicker]
}

// CollectionPick is a field listing entries of the collection key:
//
//	cms.CollectionPick(s, "reviews", "reviews").Label("Reviews").Max(6)
//
// Not translatable: the entries carry their own translations.
func CollectionPick(s *admin.S, name, collection string) *CollectionPicker {
	return CollectionField{}.Field(s, name).Set("collection", collection)
}

// Single is one entry or null instead of a list.
func (p *CollectionPicker) Single() *CollectionPicker { return p.Set("single", true) }

// Max caps the entries, whatever the mode. It panics below 1.
func (p *CollectionPicker) Max(count int) *CollectionPicker {
	if count < 1 {
		panic(fmt.Sprintf("tbtop-cms: %q: Max needs at least 1", p.FieldName()))
	}
	return p.Set("max", count)
}

// Modes are the modes the editor may pick from, the first the default. It
// panics on none or an unknown one.
func (p *CollectionPicker) Modes(modes ...PickMode) *CollectionPicker {
	var values []any
	for _, m := range modes {
		if !slices.Contains(PickModes, m) {
			panic(fmt.Sprintf("tbtop-cms: %q: Modes takes all, latest, related or manual, not %q", p.FieldName(), m))
		}
		if !slices.Contains(values, any(string(m))) {
			values = append(values, string(m))
		}
	}
	if len(values) == 0 {
		panic(fmt.Sprintf("tbtop-cms: %q: Modes needs at least one mode", p.FieldName()))
	}
	return p.Set("modes", values)
}

// collectionKeyOf is the collection a field lists.
func collectionKeyOf(f admin.Field) string {
	key, _ := access(f).Option("collection").(string)

	return key
}

func isSingleField(f admin.Field) bool { return access(f).Option("single") == true }

// limitCap is the entry cap: 1 for Single, Max when set, else 0 (none).
func limitCap(f admin.Field) int {
	if isSingleField(f) {
		return 1
	}
	if n, ok := intValue(access(f).Option("max")); ok && n > 0 {
		return int(n)
	}

	return 0
}

// allowedModes are the declared modes (all by default), less related when
// the collection has no pages field to relate by; manual when none is left.
func (c *CMS) allowedModes(f admin.Field) []PickMode {
	declared := PickModes
	if raw := asList(access(f).Option("modes")); len(raw) > 0 {
		declared = nil
		for _, m := range raw {
			declared = append(declared, PickMode(asString(m)))
		}
	}
	col, ok := c.collections[collectionKeyOf(f)]
	related := ok && relatedField(col) != ""
	var out []PickMode
	for _, m := range declared {
		if m != PickRelated || related {
			out = append(out, m)
		}
	}
	if len(out) == 0 {
		return []PickMode{PickManual}
	}

	return out
}

// collectionValue is a stored pick. Parsing never fails: an unknown or
// missing mode is the field's first, so a block added before the editor
// touched the field still shows entries.
type collectionValue struct {
	mode  PickMode
	limit int
	ids   []int64
}

func parseCollectionValue(raw any, allowed []PickMode) collectionValue {
	bag := asMap(raw)
	v := collectionValue{mode: allowed[0], limit: collectionDefaultLimit, ids: pageIDs(bag["ids"])}
	if m := PickMode(asString(bag["mode"])); slices.Contains(allowed, m) {
		v.mode = m
	}
	if n, ok := wholeNumber(bag["limit"]); ok {
		v.limit = int(max(1, n))
	}

	return v
}

// wholeNumber is an integer or a digit string, as PHP's is_int || ctype_digit.
func wholeNumber(v any) (int64, bool) {
	switch n := v.(type) {
	case float64:
		return int64(n), n == float64(int64(n))
	case int:
		return int64(n), true
	case int64:
		return n, true
	case string:
		if n == "" || strings.Trim(n, "0123456789") != "" {
			return 0, false
		}
		i, err := strconv.ParseInt(n, 10, 64)

		return i, err == nil
	}

	return 0, false
}

// Resolve implements [FieldType].
func (CollectionField) Resolve(rc *ResolveContext, v Value, f admin.Field) (any, error) {
	key := collectionKeyOf(f)
	entries := rc.Collection(key)
	picked := parseCollectionValue(v.Raw(), rc.site.allowedModes(f))
	switch picked.mode {
	case PickLatest:
		entries = slices.Clone(entries)
		slices.SortStableFunc(entries, func(a, b map[string]any) int { return entryID(b) - entryID(a) })
		entries = entries[:min(len(entries), picked.limit)]
	case PickRelated:
		entries = rc.relatedEntries(key, entries)
	case PickManual:
		entries = onlyEntries(entries, picked.ids)
	}
	if limit := limitCap(f); limit > 0 {
		entries = entries[:min(len(entries), limit)]
	}
	if isSingleField(f) {
		if len(entries) == 0 {
			return nil, nil
		}

		return entries[0], nil
	}
	out := make([]any, len(entries))
	for i, e := range entries {
		out[i] = e
	}

	return out, nil
}

func entryID(e map[string]any) int {
	id, _ := intValue(e["id"])

	return int(id)
}

// relatedEntries are those whose related pages field picks the page being
// rendered; none for a layout or a collection without such a field.
func (rc *ResolveContext) relatedEntries(key string, entries []map[string]any) []map[string]any {
	col, ok := rc.site.collections[key]
	field := ""
	if ok {
		field = relatedField(col)
	}
	if rc.Page == nil || field == "" {
		return nil
	}
	want := strconv.FormatInt(rc.Page.ID, 10)
	var out []map[string]any
	for _, e := range entries {
		for _, ref := range asList(e[field]) {
			if id := asMap(ref)["id"]; id != nil && admin.ToString(id) == want {
				out = append(out, e)

				break
			}
		}
	}

	return out
}

// onlyEntries are the entries with these ids, in the order given; drafts and
// deleted ones are not among entries, so they drop out.
func onlyEntries(entries []map[string]any, ids []int64) []map[string]any {
	byID := map[int64]map[string]any{}
	for _, e := range entries {
		id, _ := intValue(e["id"])
		byID[id] = e
	}
	var out []map[string]any
	for _, id := range ids {
		if e, ok := byID[id]; ok {
			out = append(out, e)
		}
	}

	return out
}

// Editor gives the picker its options: the search endpoint, the modes, the
// cap and its strings, and the rule that checks a pick on save.
func (CollectionField) Editor(f admin.Field, ec *EditorContext) admin.Field {
	c := ec.site
	if c == nil {
		return f
	}
	key := collectionKeyOf(f)
	col, ok := c.collections[key]
	if !ok {
		return f
	}
	modes := c.allowedModes(f)
	wire := make([]any, len(modes))
	labels := map[string]any{}
	for i, m := range modes {
		wire[i] = string(m)
	}
	for _, m := range PickModes {
		labels[string(m)] = tr(ec.ui, "collections.field.modes."+string(m))
	}
	cap := limitCap(f)
	var capValue any
	defaultLimit := collectionDefaultLimit
	if cap > 0 {
		capValue = cap
		defaultLimit = min(cap, defaultLimit)
	}
	for k, v := range map[string]any{
		"searchEndpoint":    c.cfg.AdminPath + "/entry-search",
		"allowedModes":      wire,
		"cap":               capValue,
		"defaultLimit":      defaultLimit,
		"collectionLabel":   collectionLabel(ec.ui, col, false),
		"labels":            labels,
		"limitLabel":        tr(ec.ui, "collections.field.limit"),
		"searchPlaceholder": tr(ec.ui, "collections.field.search"),
		"emptyText":         tr(ec.ui, "collections.field.empty"),
		"addLabel":          tr(ec.ui, "collections.field.add"),
		"removeLabel":       tr(ec.ui, "collections.field.remove"),
	} {
		setOption(f, k, v)
	}
	modeNames := make([]string, len(modes))
	for i, m := range modes {
		modeNames[i] = string(m)
	}
	rule := fmt.Sprintf("%s:%s,%d,%s", collectionValueRule, key, cap, strings.Join(modeNames, "+"))
	if rules, ok := f.(interface{ RuleList() []string }); !ok || !slices.Contains(rules.RuleList(), rule) {
		callFluent(f, "Rules", rule)
	}

	return f
}

// callFluent calls the field's fluent method name with string arguments.
func callFluent(field admin.Field, name string, args ...string) {
	method := reflect.ValueOf(field).MethodByName(name)
	if !method.IsValid() {
		return
	}
	in := make([]reflect.Value, len(args))
	for i, a := range args {
		in[i] = reflect.ValueOf(a)
	}
	method.Call(in)
}

// collectionValueCheck is the collection_value rule: a known mode the field
// allows, a limit within the cap, ids of entries of the collection (drafts
// may be picked: an editor lines up entries before publishing them).
func (c *CMS) collectionValueCheck(ctx *admin.Ctx, value any, params []string, _ string) (bool, string, error) {
	invalid := tr(ctx, "collections.field.invalid")
	if value == nil {
		return true, "", nil
	}
	if list, ok := value.([]any); ok && len(list) == 0 {
		return true, "", nil
	}
	bag, ok := value.(map[string]any)
	if !ok {
		return false, invalid, nil
	}
	for len(params) < 3 {
		params = append(params, "")
	}
	key, capText, modes := params[0], params[1], strings.Split(params[2], "+")
	mode, _ := bag["mode"].(string)
	if mode == "" || !slices.Contains(PickModes, PickMode(mode)) || !slices.Contains(modes, mode) {
		return false, invalid, nil
	}
	cap, _ := strconv.Atoi(capText)
	switch PickMode(mode) {
	case PickLatest:
		limit, present := bag["limit"]
		if !present || limit == nil {
			return true, "", nil
		}
		n, isInt := wholeNumber(limit)
		if !isInt || n < 1 || (cap > 0 && n > int64(cap)) {
			return false, invalid, nil
		}
	case PickManual:
		raw, present := bag["ids"]
		if !present || raw == nil {
			return true, "", nil
		}
		list, isList := raw.([]any)
		ids := pageIDs(raw)
		if !isList || len(ids) != len(list) || (cap > 0 && len(ids) > cap) {
			return false, invalid, nil
		}
		if len(ids) == 0 {
			return true, "", nil
		}
		n, err := c.store.countEntries(ctx, key, ids)
		if err != nil {
			return false, "", err
		}
		if n != len(ids) {
			return false, invalid, nil
		}
	}

	return true, "", nil
}
