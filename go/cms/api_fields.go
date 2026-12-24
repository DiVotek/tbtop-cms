package cms

import (
	"slices"
	"strconv"
	"strings"

	"github.com/DiVotek/tbtop/packages/go/admin"

	"github.com/DiVotek/tbtop-cms/go/cms/richtext"
)

/* The fields a page takes through the API: the common ones every page has, then
the type's own under fields. */

// commonField is a field every page has; the seo keys are seo.* under the locale.
type commonField struct {
	key, kind, label string
	translatable     bool
	// max is the longest text in characters; 0 for none.
	max int
}

var commonFields = []commonField{
	{"name", "text", "Name", true, 255},
	{"slug", "text", "Slug", true, 120},
	{"heading", "text", "Heading", true, 255},
	{"summary", "textarea", "Summary", true, 0},
	{"body", "richtext", "Content", true, 0},
	{"seo.title", "text", "Meta title", true, 255},
	{"seo.description", "textarea", "Meta description", true, 0},
	{"seo.focus_keyword", "text", "Focus keyword", true, 255},
	{"seo.og_title", "text", "OG title", true, 255},
	{"seo.og_description", "textarea", "OG description", true, 0},
	{"seo.canonical", "text", "Canonical URL override", true, 2048},
	{"image", "media", "Image", false, 0},
	{"og_image", "media", "OG image", false, 0},
}

// requiredText is the text a page is published with: a create needs it in
// the default locale, publish in every active one.
const requiredText = "name"

var (
	createKeys = []string{"type", "subtype", "parent_id", "external_id", "translations", "image", "og_image", "fields", "schema", "published_at", "unpublish_at", "blocks"}
	updateKeys = []string{"external_id", "translations", "image", "og_image", "fields", "subtype", "parent_id", "is_indexable", "schema", "published_at", "unpublish_at"}
)

// translationKeys are the keys under translations.{locale}: name, slug, …, seo.
func translationKeys() []string {
	var keys []string
	for _, f := range commonFields {
		if f.translatable {
			key, _, _ := strings.Cut(f.key, ".")
			keys = appendUnique(keys, key)
		}
	}

	return keys
}

// seoKeys are the keys under translations.{locale}.seo.
func seoKeys() []string {
	var keys []string
	for _, f := range commonFields {
		if k, ok := strings.CutPrefix(f.key, "seo."); ok {
			keys = append(keys, k)
		}
	}

	return keys
}

// apiField is one writable type field as GET /types/{type}/fields describes it.
type apiField struct {
	key, label, kind                 string
	required, translatable, multiple bool
	// options are a select's fixed options; nil for any value.
	options  []apiOption
	children []apiField
	// pageTypes are the type/subtype pairs a ref (pages) field offers, none
	// for any page; maxItems its PagesMax, 0 for no limit.
	pageTypes pageTypeFilter
	maxItems  int
}

type apiOption struct{ value, label string }

// translated is f with its own and its options' and children's labels
// through the host's strings.
func (f apiField) translated(ctx *admin.Ctx) apiField {
	f.label = hostText(ctx, f.label)
	if f.options != nil {
		options := make([]apiOption, len(f.options))
		for i, o := range f.options {
			options[i] = apiOption{o.value, hostText(ctx, o.label)}
		}
		f.options = options
	}
	if f.children != nil {
		children := make([]apiField, len(f.children))
		for i, child := range f.children {
			children[i] = child.translated(ctx)
		}
		f.children = children
	}

	return f
}

func (f apiField) describe() *Object {
	out := Obj("key", f.key, "label", f.label, "kind", f.kind, "required", f.required, "translatable", f.translatable)
	if f.multiple {
		out.Set("multiple", true)
	}
	if f.options != nil {
		list := make([]any, len(f.options))
		for i, o := range f.options {
			list[i] = Obj("value", o.value, "label", o.label)
		}
		out.Set("options", list)
	}
	if len(f.pageTypes) > 0 {
		out.Set("page_types", []string(f.pageTypes))
	}
	if f.maxItems > 0 {
		out.Set("max", f.maxItems)
	}
	if len(f.children) > 0 {
		list := make([]any, len(f.children))
		for i, c := range f.children {
			list[i] = c.describe()
		}
		out.Set("children", list)
	}

	return out
}

// apiTypeFields are a type's own fields as the API sees them: the supported
// kinds, in order.
type apiTypeFields []apiField

var apiValueKinds = []string{"text", "textarea", "richtext", "tags", "select", "media", "repeater"}

// apiFieldsOf are the fields of page type key; none for a type the cms does not know.
func (c *CMS) apiFieldsOf(s *admin.S, key string) apiTypeFields {
	entry, ok := c.pageTypes[key]
	if !ok {
		return nil
	}
	var out apiTypeFields
	// A field the API has no kind for (a link, a collection pick, a host's
	// FieldType) is json: stored as sent, as in a block.
	for _, field := range formFields(entry.pageType.Fields(s)) {
		out = append(out, looseAPIField(field).translated(s.Ctx()))
	}

	return out
}

// apiFieldsFor are what a page of typ with subtype sub stores under fields:
// the base type's, then the subtype's, which wins a key both declare (as the
// editor saves them).
func (c *CMS) apiFieldsFor(s *admin.S, typ, sub string) apiTypeFields {
	out := c.apiFieldsOf(s, typ)
	if sub == "" || sub == typ {
		return out
	}
	for _, f := range c.apiFieldsOf(s, sub) {
		if i := slices.IndexFunc(out, func(g apiField) bool { return g.key == f.key }); i >= 0 {
			out[i] = f
		} else {
			out = append(out, f)
		}
	}

	return out
}

func toAPIField(field admin.Field) (apiField, bool) {
	info := infoOf(field, false)
	kind := info.kind
	if info.resolver == (Pages{}).Kind() {
		kind = "ref"
	} else if !slices.Contains(apiValueKinds, kind) || (info.marked && info.resolver != kind) {
		return apiField{}, false
	}
	var children []apiField
	if kind == "repeater" {
		// A row the API cannot fill whole is not offered at all.
		for _, child := range info.children {
			c, ok := toAPIField(child)
			if !ok {
				return apiField{}, false
			}
			children = append(children, c)
		}
	}
	required := isRequired(field)
	label := access(field).LabelText()
	if label == "" {
		label = info.name
	}
	f := apiField{
		key: info.name, label: label, kind: kind, required: required,
		translatable: info.translatable && len(info.children) == 0, multiple: info.multiple, children: children,
	}
	if kind == "select" {
		f.options = selectOptions(access(field).Option("options"))
	}
	if kind == "ref" {
		f.pageTypes, f.maxItems = typeFilterOf(field), maxRule(field)
	}

	return f, true
}

func selectOptions(v any) []apiOption {
	var out []apiOption
	for _, item := range anyList(v) {
		o := asMap(item)
		value, ok := PHPString(o["value"])
		if !ok || o["value"] == nil {
			continue
		}
		label, _ := o["label"].(string)
		if label == "" {
			label = value
		}
		out = append(out, apiOption{value, label})
	}

	return out
}

func (fs apiTypeFields) keys() []string {
	out := make([]string, len(fs))
	for i, f := range fs {
		out[i] = f.key
	}

	return out
}

func (fs apiTypeFields) get(key string) (apiField, bool) {
	i := slices.IndexFunc(fs, func(f apiField) bool { return f.key == key })
	if i < 0 {
		return apiField{}, false
	}

	return fs[i], true
}

// overlay lays input over the stored fields: a field the input does not name
// keeps its value, a translatable one keeps the locales the input does not name.
func (fs apiTypeFields) overlay(stored, input map[string]any) map[string]any {
	if stored == nil {
		stored = map[string]any{}
	}
	for _, key := range sortedKeys(input) {
		f, ok := fs.get(key)
		if !ok {
			continue
		}
		value := input[key]
		if locales, isMap := value.(map[string]any); f.translatable && isMap {
			// A copy: the page memoizes its stored values, and a save that
			// changed them in place would look like no change at all.
			merged := cloneMap(asMap(stored[key]))
			for locale, v := range locales {
				merged[locale] = toStorage(f, v)
			}
			stored[key] = merged

			continue
		}
		stored[key] = toStorage(f, value)
	}

	return stored
}

// present are stored values as the API gives them: richtext as HTML, media
// ids as integers.
func (fs apiTypeFields) present(stored map[string]any) map[string]any {
	out := make(map[string]any, len(stored))
	for key, value := range stored {
		// A key no field declares (an old field's, a migration's
		// _linksBefore…) stays stored but is not shown: an agent would send
		// it back and be refused.
		if f, ok := fs.get(key); ok {
			out[key] = mapLocales(f, value, toWire)
		}
	}

	return out
}

func mapLocales(f apiField, value any, conv func(apiField, any) any) any {
	if locales, ok := value.(map[string]any); f.translatable && ok {
		out := make(map[string]any, len(locales))
		for locale, v := range locales {
			out[locale] = conv(f, v)
		}

		return out
	}

	return conv(f, value)
}

func toStorage(f apiField, value any) any {
	switch f.kind {
	case "richtext":
		if text, ok := value.(string); ok && strings.TrimSpace(text) != "" {
			return richtext.FromHTML(text)
		}

		return nil
	case "media":
		// Media ids are stored as strings, as the admin's picker leaves them.
		if f.multiple {
			out := []any{}
			for _, id := range anyList(value) {
				out = append(out, idText(id))
			}

			return out
		}
		if value == nil || value == "" {
			return nil
		}

		return idText(value)
	case "repeater":
		return mapRows(f, value, toStorage)
	}

	return value
}

func toWire(f apiField, value any) any {
	switch f.kind {
	case "richtext":
		if value == nil {
			return nil
		}

		return richtext.ToHTMLWith(value, richtext.StoredImages)
	case "media":
		if list, ok := value.([]any); ok {
			out := make([]any, len(list))
			for i, id := range list {
				out[i] = mediaID(id)
			}

			return out
		}

		return mediaID(value)
	case "repeater":
		return mapRows(f, value, toWire)
	}

	return value
}

func mapRows(f apiField, value any, conv func(apiField, any) any) any {
	list, ok := value.([]any)
	if !ok {
		return value
	}
	out := make([]any, len(list))
	for i, row := range list {
		m, ok := row.(map[string]any)
		if !ok {
			out[i] = row

			continue
		}
		next := make(map[string]any, len(m))
		for k, v := range m {
			next[k] = v
		}
		for _, child := range f.children {
			if v, ok := m[child.key]; ok {
				next[child.key] = mapLocales(child, v, conv)
			}
		}
		out[i] = next
	}

	return out
}

func idText(id any) string {
	s, _ := PHPString(id)

	return s
}

// mediaID is a numeric id as an integer; anything else as stored.
func mediaID(value any) any {
	if s, ok := value.(string); ok {
		if n, ok := asInteger(s); ok {
			return n
		}
	}
	if f, ok := value.(float64); ok {
		if n, ok := asInteger(f); ok {
			return n
		}
	}

	return value
}

// labelKey is the field's label in the cms's lang files, the one the page
// editor shows: pages.fields.seo_title, pages.fields.og_title, ….
func (f commonField) labelKey() string {
	key := strings.TrimPrefix(f.key, "seo.og_")
	if key != f.key {
		return "pages.fields.og_" + key
	}

	return "pages.fields." + strings.ReplaceAll(f.key, ".", "_")
}

// commonAPIFields are the fields every page has, labelled in the panel's
// UI locale.
func commonAPIFields(t translate) apiTypeFields {
	out := make(apiTypeFields, 0, len(commonFields))
	for _, f := range commonFields {
		label := t(f.labelKey())
		if label == "" || label == f.labelKey() {
			label = f.label
		}
		out = append(out, apiField{key: f.key, label: label, kind: f.kind, required: f.key == requiredText, translatable: f.translatable})
	}

	return out
}

// brief is the field in one line for an agent: `key (label): kind, flags`,
// a select's values and a repeater's row inline.
func (f apiField) brief(prefix string) string {
	var b strings.Builder
	b.WriteString(prefix + f.key)
	if f.label != "" && !strings.EqualFold(f.label, f.key) {
		b.WriteString(" (" + f.label + ")")
	}
	b.WriteString(": " + f.kind)
	if len(f.options) > 0 {
		values := make([]string, len(f.options))
		for i, o := range f.options {
			values[i] = o.value
		}
		b.WriteString(" [" + strings.Join(values, "|") + "]")
	}
	if len(f.children) > 0 {
		rows := make([]string, len(f.children))
		for i, c := range f.children {
			rows[i] = c.brief("")
		}
		b.WriteString(" of {" + strings.Join(rows, "; ") + "}")
	}
	for _, flag := range []struct {
		on   bool
		name string
	}{{f.required, "required"}, {f.translatable, "translatable"}, {f.multiple, "multiple"}} {
		if flag.on {
			b.WriteString(", " + flag.name)
		}
	}

	return b.String()
}

func briefFields(fs apiTypeFields, prefix string) []any {
	out := make([]any, len(fs))
	for i, f := range fs {
		out[i] = f.brief(prefix)
	}

	return out
}

// describeFields is GET /types/{type}/fields: the common fields, labelled in
// the panel's UI locale like the page editor, then the type's under fields.
func describeFields(fs apiTypeFields, t translate) []any {
	var out []any
	for _, f := range commonFields {
		label := t(f.labelKey())
		if label == "" || label == f.labelKey() {
			label = f.label
		}
		out = append(out, apiField{
			key: f.key, label: label, kind: f.kind, required: f.key == requiredText, translatable: f.translatable,
		}.describe())
	}
	for _, f := range fs {
		d := f.describe()
		d.Set("key", "fields."+f.key)
		out = append(out, d)
	}

	return out
}

// maxRule is the field's max:N rule, 0 without one.
func maxRule(field admin.Field) int {
	rules, ok := field.(interface{ RuleList() []string })
	if !ok {
		return 0
	}
	for _, rule := range rules.RuleList() {
		if n, isMax := strings.CutPrefix(rule, "max:"); isMax {
			if v, err := strconv.Atoi(n); err == nil {
				return v
			}
		}
	}

	return 0
}
