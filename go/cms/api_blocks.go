package cms

import (
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/DiVotek/tbtop/packages/go/admin"
	"go.laravel.com/db"
)

/* Blocks through the API, media by URL, and the page version a write is
checked against.

A page answer lists its blocks in order: {id, kind, active, data} for an
inline block, {id, kind, active, shared} for a placed shared block, with
"registered": false on a row whose kind the site no longer has. data holds the
values the way type fields come (richtext as HTML, media ids as integers).
PUT pages/{id}/blocks replaces the list; GET blocks describes every kind.

A media value (image, og_image, a media field of the type or of a block)
takes {url, alt, name} as well as an id: the file is imported into the
library first, through the same import as POST media.

Every page answer carries lock_version and the ETag "{lock_version}"; a write
sent with If-Match is refused with 412 when the page moved on since. */

// errAPIStale: the page moved past the If-Match version during the write.
var errAPIStale = errors.New("cms: the page changed since the client read it")

// pageETag is the ETag of a page at version.
func pageETag(version int64) string { return `"` + strconv.FormatInt(version, 10) + `"` }

// ifMatch is the version If-Match names, -1 when none; false when the
// header is not a page ETag.
func (a *apiCall) ifMatch() (int64, bool) {
	raw := a.version
	if a.params == nil {
		raw = a.r.Header.Get("If-Match")
	}
	raw = strings.TrimSpace(raw)
	if raw == "" || raw == "*" {
		return -1, true
	}
	raw = strings.Trim(strings.TrimPrefix(raw, "W/"), `"`)
	n, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || n < 0 {
		return 0, false
	}

	return n, true
}

// guard is the refusal of a write to p whose If-Match is not p's version
// (nil when it matches or none was sent), and the version to write at.
func (a *apiCall) guard(p *PageRow) (*apiAnswer, int64) {
	want, ok := a.ifMatch()
	if !ok {
		bad := apiMessage(400, "The If-Match header must be the ETag of the page.")

		return &bad, -1
	}
	if want >= 0 && want != p.LockVersion {
		stale := staleAnswer(p.LockVersion)

		return &stale, -1
	}

	return nil, want
}

func staleAnswer(current int64) apiAnswer {
	return apiAnswer{
		status: 412,
		body:   Obj("message", "It changed since you read it: read it again and resend.", "lock_version", current),
		etag:   pageETag(current),
	}
}

// staleNow is the 412 after a write lost the race: it names the version now stored.
func (a *apiCall) staleNow(id int64) (apiAnswer, error) {
	p, err := a.c.store.page(a, id)
	if err != nil || p == nil {
		return apiNoPage(), err
	}

	return staleAnswer(p.LockVersion), nil
}

// isRequired reads a field's required flag or rule.
func isRequired(field admin.Field) bool {
	if access(field).Option("required") == true {
		return true
	}
	rules, ok := field.(interface{ RuleList() []string })

	return ok && slices.Contains(rules.RuleList(), "required")
}

// apiBlockFields are block kind's fields as the API sees them; a field of a
// kind the API does not map is "json": its value is stored as sent.
func (c *CMS) apiBlockFields(s *admin.S, kind string) (apiTypeFields, bool) {
	entry, ok := c.blocks[kind]
	if !ok {
		return nil, false
	}
	out := apiTypeFields{}
	for _, field := range formFields(entry.fields(s)) {
		out = append(out, looseAPIField(field).translated(s.Ctx()))
	}

	return out, true
}

// looseAPIField is a block field as the API describes it: one it cannot
// check is kind json, and a repeater of those still lists its row's fields,
// so an agent knows what a row holds.
func looseAPIField(field admin.Field) apiField {
	if f, ok := toAPIField(field); ok {
		return f
	}
	info := infoOf(field, false)
	label := access(field).LabelText()
	if label == "" {
		label = info.name
	}
	f := apiField{
		key: info.name, label: label, kind: "json", required: isRequired(field),
		translatable: info.translatable && len(info.children) == 0,
	}
	for _, child := range info.children {
		f.children = append(f.children, looseAPIField(child))
	}

	return f
}

// blockKinds is GET /blocks: every registered kind with its fields.
func (a *apiCall) blockKinds() (apiAnswer, error) {
	s := a.s()
	data := []any{}
	for _, kind := range a.c.blockOrder {
		entry := a.c.blocks[kind]
		fields, _ := a.c.apiBlockFields(s, entry.kind)
		list := make([]any, len(fields))
		for i, f := range fields {
			list[i] = f.describe()
		}
		item := Obj("kind", entry.kind, "label", hostText(s.Ctx(), entry.label()))
		if d, ok := entry.block.(Described); ok {
			item.Set("description", hostText(s.Ctx(), d.Description()))
		}
		item.Set("fields", list)
		data = append(data, item)
	}

	return apiJSON(200, Obj("data", data)), nil
}

// blocksJSON are a block list (a page's, a layout area's) as the API gives it.
func (a *apiCall) blocksJSON(content []any) []any {
	s := a.s()
	out := []any{}
	for _, row := range blockRows(content) {
		kind := rowKind(row)
		item := Obj("id", rowID(row), "kind", kind, "active", row["active"] != false)
		fields, registered := a.c.apiBlockFields(s, kind)
		if !registered {
			item.Set("registered", false)
		}
		if ref, ok := sharedRef(row); ok {
			item.Set("shared", ref)
		} else {
			data := asMap(row["data"])
			if data == nil {
				data = map[string]any{}
			}
			if registered {
				data = fields.present(data)
			}
			item.Set("data", data)
		}
		out = append(out, item)
	}

	return out
}

// starterJSON is a category's starters, read-only: by new-child type, the
// {id, kind} of each block a new page there starts with.
func starterJSON(p *PageRow) *Object {
	out := &Object{}
	for _, typ := range starterTypes {
		list := []any{}
		for _, el := range p.starterOf(typ) {
			list = append(list, Obj("id", asString(el["id"]), "kind", asString(el["kind"])))
		}
		out.Set(typ, list)
	}

	return out
}

// pageAnswer is stored page p as one page's answer, its draft over it.
func (a *apiCall) pageAnswer(status int, p *PageRow) (apiAnswer, error) {
	t, err := a.target(p)
	if err != nil {
		return apiAnswer{}, err
	}

	return a.targetAnswer(status, t)
}

// targetAnswer is t.page as one page's answer: its blocks and its ETag too
// (and a category's starter_blocks).
func (a *apiCall) targetAnswer(status int, t blockTarget) (apiAnswer, error) {
	p := t.page
	body, err := a.pageJSON(t)
	if err != nil {
		return apiAnswer{}, err
	}
	body.Set("blocks", a.blocksJSON(p.Content()))
	if p.Type == categoryType {
		body.Set("starter_blocks", starterJSON(p))
	}

	return apiAnswer{status: status, body: body, etag: pageETag(p.LockVersion)}, nil
}

// blockItem is one checked item of a PUT blocks list, its data still to be
// imported and laid over what the block held.
type blockItem struct {
	row    map[string]any
	fields apiTypeFields
	key    string
	stored map[string]any
	values map[string]any
}

// putBlocks is PUT /pages/{id}/blocks: the page's whole block list, in
// order. An item with the id of a block the page holds keeps that block (its
// kind too) and lays data over its values; an item without id is a new block
// of kind. shared places a shared block (a new item takes its kind, so kind
// may be left out), null turns a placed
// one back into an inline copy. active defaults to what the block was, true
// for a new one. A block of a kind the site no longer has is kept by its id,
// as stored. A required field must hold a value while the block is active.
func (a *apiCall) putBlocks() (apiAnswer, error) {
	t, refused, err := a.open()
	if refused != nil || err != nil {
		return deref(refused), err
	}
	p := t.page
	refusal, expected := a.guard(p)
	if refusal != nil {
		return *refusal, nil
	}
	var errs apiErrors
	publish := a.takePublish(t, &errs)
	if !errs.empty() {
		return apiInvalid(&errs), nil
	}
	content, invalid, err := a.blocksInput(p.Content())
	if invalid != nil || err != nil {
		return deref(invalid), err
	}
	// A list that leaves the blocks as they are writes nothing: the page's
	// updated_at (its dateModified) and version stay.
	if sameBlocks(content, p.Content()) && !publish {
		return a.targetAnswer(200, t)
	}

	return a.writeTarget(t, db.Values{"content": jsonColumn(content)}, expected, nil, publish)
}

// sameBlocks reports two block lists that differ at most in their rows'
// sort keys, which only repeat the list's order.
func sameBlocks(a, b []any) bool {
	norm := func(list []any) string {
		out := make([]any, len(list))
		for i, raw := range list {
			if row := asMap(raw); row != nil {
				row = cloneMap(row)
				delete(row, "sort")
				raw = row
			}
			out[i] = raw
		}

		return jsonColumn(out)
	}

	return len(a) == len(b) && norm(a) == norm(b)
}

// blocksInput is the {blocks} sent, checked against the list held now: the
// new list to store, or 422.
func (a *apiCall) blocksInput(held []any) ([]any, *apiAnswer, error) {
	var errs apiErrors
	unknownKeys(a.input, []string{"blocks"}, &errs)
	content, err := a.blocksFrom(held, a.input, &errs)
	if err != nil || !errs.empty() {
		return nil, ptr(apiInvalid(&errs)), err
	}

	return content, nil, nil
}

// blocksFrom is input's blocks list checked against the list held now: the
// new list to store, its errors in errs.
func (a *apiCall) blocksFrom(held []any, input map[string]any, errs *apiErrors) ([]any, error) {
	list, isList := input["blocks"].([]any)
	// An empty list is a list: it removes every block.
	if v, present := input["blocks"]; !present || v == nil {
		errs.add("blocks", msgRequired("blocks"))
	} else if !isList {
		errs.add("blocks", msgNotArray("blocks"))
	}
	rows, items, err := a.blockList(held, list, errs)
	if err != nil {
		return nil, err
	}
	if errs.empty() {
		for _, item := range items {
			if err := a.importURLs(item.fields, item.values, dataKey(item.key), errs); err != nil {
				return nil, err
			}
		}
	}
	if !errs.empty() {
		return nil, nil
	}
	for _, item := range items {
		item.row["data"] = item.fields.overlay(item.stored, item.values)
	}
	content := make([]any, len(rows))
	for i, row := range rows {
		content[i] = row
	}

	return content, nil
}

// patchBlock is PATCH /pages/{id}/blocks/{block}: one block's data laid
// over its values, field by field (a repeater's rows are replaced whole),
// and its active; the page's other blocks stay. The answer adds changes,
// the values the write moved.
func (a *apiCall) patchBlock() (apiAnswer, error) {
	t, refused, err := a.open()
	if refused != nil || err != nil {
		return deref(refused), err
	}
	p := t.page
	refusal, expected := a.guard(p)
	if refusal != nil {
		return *refusal, nil
	}
	id := a.param("block")
	var errs apiErrors
	publish := a.takePublish(t, &errs)
	unknownKeys(a.input, []string{"data", "active"}, &errs)
	list := []any{}
	var before map[string]any
	for _, row := range blockRows(p.Content()) {
		item := map[string]any{"id": rowID(row)}
		if rowID(row) == id {
			before = cloneMap(row)
			if v, ok := a.input["active"]; ok {
				item["active"] = v
			}
			if v, ok := a.input["data"]; ok {
				item["data"] = a.byLocaleOver(asMap(row["data"]), v)
			}
		}
		list = append(list, item)
	}
	if before == nil {
		return apiMessage(404, "The page has no block "+id+": its blocks and their ids are in the page."), nil
	}
	content, err := a.blocksFrom(p.Content(), map[string]any{"blocks": list}, &errs)
	if err != nil || !errs.empty() {
		return apiInvalid(&errs), err
	}
	var after map[string]any
	for _, row := range blockRows(content) {
		if rowID(row) == id {
			after = row
		}
	}
	answer := apiAnswer{}
	if sameBlocks(content, p.Content()) && !publish {
		answer, err = a.targetAnswer(200, t)
	} else {
		answer, err = a.writeTarget(t, db.Values{"content": jsonColumn(content)}, expected, nil, publish)
	}
	if page, ok := answer.body.(*Object); ok && err == nil && answer.status < 400 {
		page.Set("changes", blockChanges(before, after))
	}

	return answer, err
}

// byLocaleOver is sent with each translatable value laid over the one held,
// locale by locale: {title: {uk: "…"}} keeps title's en. Anything else
// (a repeater's rows among it) is sent as it is.
func (a *apiCall) byLocaleOver(held map[string]any, sent any) any {
	data, ok := sent.(map[string]any)
	if !ok {
		return sent
	}
	out := cloneMap(data)
	for k, v := range data {
		was, now := asMap(held[k]), asMap(v)
		if was == nil || now == nil || !a.locales.keyed(was) || !a.locales.keyed(now) {
			continue
		}
		merged := cloneMap(was)
		for locale, text := range now {
			merged[locale] = text
		}
		out[k] = merged
	}

	return out
}

// blockChanges are the values a block write moved, a line each: its path in
// the block (data.items.2.answer.uk, active), was and now, texts clipped.
func blockChanges(before, after map[string]any) []any {
	was, now := map[string]any{}, map[string]any{}
	flatten("data", before["data"], was)
	flatten("data", after["data"], now)
	was["active"], now["active"] = before["active"], after["active"]
	keys := map[string]bool{}
	for k := range was {
		keys[k] = true
	}
	for k := range now {
		keys[k] = true
	}
	out := []any{}
	for _, k := range sortedKeys(keys) {
		if jsonColumn(was[k]) != jsonColumn(now[k]) {
			out = append(out, Obj("path", k, "was", clipped(was[k]), "now", clipped(now[k])))
		}
	}

	return out
}

// flatten puts v's leaves into out by their dotted path under prefix.
func flatten(prefix string, v any, out map[string]any) {
	switch t := v.(type) {
	case map[string]any:
		for k, item := range t {
			flatten(prefix+"."+k, item, out)
		}
	case []any:
		for i, item := range t {
			flatten(fmt.Sprintf("%s.%d", prefix, i), item, out)
		}
	default:
		out[prefix] = v
	}
}

// clipped is a value as a change shows it: a long text cut to 80 runes.
func clipped(v any) any {
	if text, ok := v.(string); ok && utf8.RuneCountInString(text) > 80 {
		return string([]rune(text)[:80]) + "…"
	}

	return v
}

// dataKey is where an item's data errors go: blocks.0.data, or data for a
// block sent alone.
func dataKey(key string) string {
	if key == "" {
		return "data"
	}

	return key + ".data"
}

// writePage writes values to p at version expected (-1 for any) and answers
// with the page, or 412 when it moved on meanwhile.
func (a *apiCall) writePage(p *PageRow, values db.Values, expected int64, slugs map[string]string) (apiAnswer, error) {
	// A write that leaves the page as it is writes nothing: its updated_at
	// (the sitemap lastmod, dateModified) and version stay.
	if (expected < 0 || expected == p.LockVersion) && !pageWriteChanges(p, values) {
		moved, err := a.c.slugsMove(a, p, slugs)
		if err != nil {
			return apiAnswer{}, err
		}
		if !moved {
			return a.pageAnswer(200, p)
		}
	}
	var answer apiAnswer
	err := audited(a, auditPage, p.ID, statusEvent(p.Status, asString(values["status"])), nil, func() error {
		written, err := a.c.store.updatePageIf(a, p.ID, values, a.token.userID, expected)
		if err != nil {
			return err
		}
		if !written {
			return errAPIStale
		}
		if err := a.c.writePageRefs(a, p.ID); err != nil {
			return err
		}
		if err := a.c.recordSave(a, p, a.token.userID); err != nil {
			return err
		}
		answer, err = a.saved(p.ID, slugs, 200)

		return err
	})
	if errors.Is(err, errAPIStale) {
		return a.staleNow(p.ID)
	}

	return answer, err
}

// blockList checks the items of a PUT blocks list against the page's blocks:
// the rows to store, in order, and the inline items whose data is still to
// be written.
func (a *apiCall) blockList(content []any, list []any, errs *apiErrors) ([]map[string]any, []*blockItem, error) {
	held := map[string]map[string]any{}
	for _, row := range blockRows(content) {
		held[rowID(row)] = row
	}
	seen := map[string]bool{}
	s := a.s()
	var rows []map[string]any
	var items []*blockItem
	for i, raw := range list {
		key := fmt.Sprintf("blocks.%d", i)
		item, ok := raw.(map[string]any)
		if !ok {
			errs.add(key, msgNotArray(key))

			continue
		}
		// registered is a key the answer gives (a kind the site lacks):
		// a block read and sent back as it is passes.
		for _, k := range sortedKeys(item) {
			if !slices.Contains([]string{"id", "kind", "active", "data", "shared", "registered"}, k) {
				errs.add(key+"."+k, "The API does not accept "+key+"."+k+".")
			}
		}
		before := len(errs.keys)
		base := a.heldBlock(item, key, held, seen, errs)
		if len(errs.keys) > before {
			continue
		}
		if base == nil {
			var err error
			if item, err = a.kindOfShared(item); err != nil {
				return nil, nil, err
			}
		}
		row := a.blockRow(item, key, base, i, errs)
		if row == nil {
			continue
		}
		fields, registered := a.c.apiBlockFields(s, rowKind(row))
		if !registered {
			// Only a held row reaches here: kept as stored.
			if _, has := item["data"]; has {
				errs.add(key+".data", "A block of a kind the site no longer has keeps its stored values.")
			}
			rows = append(rows, row)

			continue
		}
		next, err := a.placeShared(item, key, row, base, errs)
		if err != nil {
			return nil, nil, err
		}
		rows = append(rows, row)
		if !next {
			continue
		}
		if b := a.inlineBlock(item, key, row, fields, errs); b != nil {
			items = append(items, b)
		}
	}

	return rows, items, nil
}

// kindOfShared is a new item that places a shared block and names no kind,
// with the shared block's kind: {"shared": 12} is enough. Any other item, or a
// shared id that names no block, is returned as sent (placeShared refuses it).
func (a *apiCall) kindOfShared(item map[string]any) (map[string]any, error) {
	if kind, has := item["kind"]; has && kind != nil {
		return item, nil
	}
	ref, ok := asInteger(item["shared"])
	if !ok || ref <= 0 {
		return item, nil
	}
	shared, err := a.c.store.sharedBlock(a, ref)
	if err != nil || shared == nil {
		return item, err
	}
	out := cloneMap(item)
	out["kind"] = shared.Kind

	return out, nil
}

// heldBlock is the page's block the item names by id (nil for a new one).
func (a *apiCall) heldBlock(item map[string]any, key string, held map[string]map[string]any, seen map[string]bool, errs *apiErrors) map[string]any {
	v, present := item["id"]
	if isMissing(v, present) {
		return nil
	}
	id, ok := v.(string)
	switch {
	case !ok:
		errs.add(key+".id", msgNotString(key+".id"))
	case held[id] == nil:
		errs.add(key+".id", fmt.Sprintf("The list has no block [%s]; leave id out for a new block.", id))
	case seen[id]:
		errs.add(key+".id", fmt.Sprintf("The block [%s] is listed twice.", id))
	default:
		seen[id] = true

		return held[id]
	}

	return nil
}

// blockRow is the stored row an item starts from: the held row with its
// new place and active flag, or a new row of the item's kind.
func (a *apiCall) blockRow(item map[string]any, key string, base map[string]any, sort int, errs *apiErrors) map[string]any {
	kind, _ := item["kind"].(string)
	if v, has := item["kind"]; has && v != nil {
		if _, ok := v.(string); !ok {
			errs.add(key+".kind", msgNotString(key+".kind"))

			return nil
		}
	}
	if base != nil {
		if kind != "" && kind != rowKind(base) {
			errs.add(key+".kind", "A block keeps its kind: leave id out to add a block of another kind.")

			return nil
		}
	} else if kind == "" {
		errs.add(key+".kind", msgRequired(key+".kind"))

		return nil
	} else if _, ok := a.c.blocks[kind]; !ok {
		errs.add(key+".kind", fmt.Sprintf("Block kind [%s] is not registered.", kind))

		return nil
	}
	row := map[string]any{"id": newBlockID(), "kind": kind, "active": true, "data": map[string]any{}}
	if base != nil {
		row = cloneMap(base)
	}
	row["sort"] = sort
	if v, has := item["active"]; has {
		b, ok := v.(bool)
		if !ok {
			errs.add(key+".active", fmt.Sprintf("The %s field must be true or false.", key+".active"))

			return nil
		}
		row["active"] = b
	}

	return row
}

// placeShared handles the item's shared key: it places a shared block of the
// row's kind, or turns a placed one into an inline copy. true when the row
// is inline after it, its data still to be written.
func (a *apiCall) placeShared(item map[string]any, key string, row, base map[string]any, errs *apiErrors) (bool, error) {
	v, has := item["shared"]
	_, wasShared := sharedRef(row)
	switch {
	case !has:
		return !wasShared, nil
	case v == nil:
		if wasShared {
			source, err := a.heldSharedData(base)
			if err != nil {
				return false, err
			}
			delete(row, "shared")
			row["data"] = source
		}

		return true, nil
	}
	ref, ok := asInteger(v)
	if !ok || ref <= 0 {
		errs.add(key+".shared", msgNotInteger(key+".shared"))

		return false, nil
	}
	if _, hasData := item["data"]; hasData {
		errs.add(key+".data", "A placed shared block takes no data: change the shared block itself.")

		return false, nil
	}
	shared, err := a.c.store.sharedBlock(a, ref)
	if err != nil {
		return false, err
	}
	if shared == nil || shared.Kind != rowKind(row) {
		errs.add(key+".shared", fmt.Sprintf("There is no shared block [%d] of kind [%s].", ref, rowKind(row)))

		return false, nil
	}
	delete(row, "data")
	row["shared"] = ref

	return false, nil
}

// heldSharedData are the values of the shared block a held row places, as
// the admin's detach copies them.
func (a *apiCall) heldSharedData(base map[string]any) (map[string]any, error) {
	ref, ok := sharedRef(base)
	if !ok {
		return map[string]any{}, nil
	}
	source, err := a.c.store.sharedBlock(a, ref)
	if err != nil || source == nil {
		return map[string]any{}, err
	}

	return source.Data(), nil
}

// inlineBlock checks an inline item's data against its kind's fields.
func (a *apiCall) inlineBlock(item map[string]any, key string, row map[string]any, fields apiTypeFields, errs *apiErrors) *blockItem {
	data, present := item["data"]
	if present && data != nil && !fitsArrayOf(errs, dataKey(key), data, fields.keys()) {
		return nil
	}
	values := asMap(data)
	if values == nil {
		values = map[string]any{}
	}
	stored := cloneMap(asMap(row["data"]))
	rules := pageRules{locales: a.locales}
	for _, f := range fields {
		fieldKey := dataKey(key) + "." + f.key
		value, has := values[f.key]
		if has {
			rules.fieldValue(f, fieldKey, value, errs)
		} else {
			value = stored[f.key]
		}
		if f.required && row["active"] != false && a.blankValue(f, value) {
			errs.add(fieldKey, msgRequired(fieldKey))
		}
	}
	return &blockItem{row: row, fields: fields, key: key, stored: stored, values: values}
}

// blankValue: a required field without a value (a translatable one without
// one in the default locale).
func (a *apiCall) blankValue(f apiField, value any) bool {
	if locales, ok := value.(map[string]any); f.translatable && ok {
		value = locales[a.locales.def]
	}
	switch v := value.(type) {
	case nil:
		return true
	case string:
		return strings.TrimSpace(v) == ""
	case []any:
		return len(v) == 0
	}

	return false
}

// isMediaURL is a media value given as {url, alt, name}.
func isMediaURL(value any) bool {
	m, ok := value.(map[string]any)
	if !ok {
		return false
	}
	link, _ := m["url"].(string)
	if !isWebURL(link) {
		return false
	}
	for k, v := range m {
		if k == "url" {
			continue
		}
		if _, isString := v.(string); (k != "alt" && k != "name") || (v != nil && !isString) {
			return false
		}
	}

	return true
}

// importURLs replaces each {url, alt, name} a media field of fs holds in
// values with the id of the file imported from url; a refusal is an error at
// the field's key.
func (a *apiCall) importURLs(fs apiTypeFields, values map[string]any, base string, errs *apiErrors) error {
	for _, f := range fs {
		v, ok := values[f.key]
		if !ok {
			continue
		}
		next, err := a.importIn(f, base+"."+f.key, v, errs)
		if err != nil {
			return err
		}
		values[f.key] = next
	}

	return nil
}

func (a *apiCall) importIn(f apiField, key string, value any, errs *apiErrors) (any, error) {
	if locales, ok := value.(map[string]any); f.translatable && ok && !isMediaURL(value) {
		inner := f
		inner.translatable = false
		for _, locale := range sortedKeys(locales) {
			next, err := a.importIn(inner, key+"."+locale, locales[locale], errs)
			if err != nil {
				return nil, err
			}
			locales[locale] = next
		}

		return locales, nil
	}
	switch f.kind {
	case "media":
		if list, ok := value.([]any); ok {
			for i, item := range list {
				next, err := a.importOne(fmt.Sprintf("%s.%d", key, i), item, errs)
				if err != nil {
					return nil, err
				}
				list[i] = next
			}

			return list, nil
		}

		return a.importOne(key, value, errs)
	case "repeater":
		rows, _ := value.([]any)
		for i, raw := range rows {
			if row, ok := raw.(map[string]any); ok {
				if err := a.importURLs(f.children, row, fmt.Sprintf("%s.%d", key, i), errs); err != nil {
					return nil, err
				}
			}
		}
	}

	return value, nil
}

// importOne imports a {url, alt, name} value; any other value stays.
func (a *apiCall) importOne(key string, value any, errs *apiErrors) (any, error) {
	if !isMediaURL(value) {
		return value, nil
	}
	m := value.(map[string]any)
	link, _ := m["url"].(string)
	alt, _ := m["alt"].(string)
	name, _ := m["name"].(string)
	item, refusal, err := a.importFile(link, name, alt)
	if err != nil {
		return nil, err
	}
	if refusal != "" {
		errs.add(key, refusal)

		return value, nil
	}

	return item.ID, nil
}
