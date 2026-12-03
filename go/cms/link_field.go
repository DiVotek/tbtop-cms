package cms

import (
	"encoding/json"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/DiVotek/tbtop/packages/go/admin"
	"go.laravel.com/auth"
	"go.laravel.com/db"
	"go.laravel.com/web"
)

/* The link field in the editor: its options (page search endpoint, locales,
strings), the link_shape rule and POST {admin}/link/page-search. A port of
PHP Link::toNode, LinkShapeValidator and LinkPageSearchController. */

// linkShapeRule is the host rule that checks a stored link.
const linkShapeRule = "link_shape"

// linkPageSearchPath is the page search under the admin path.
const linkPageSearchPath = "/link/page-search"

// linkPageSearchLimit is the relation search cap (PHP RelationSearchLimit).
const linkPageSearchLimit = 50

// linkLabelMax is the longest link text.
const linkLabelMax = 255

// Editor gives the link editor its page search, the editor's locales and
// its strings, and the link_shape rule.
func (Link) Editor(f admin.Field, ec *EditorContext) admin.Field {
	c := ec.site
	if c == nil {
		return f
	}
	ui := ec.ui
	strs := func(group string, keys ...string) map[string]any {
		out := map[string]any{}
		for _, k := range keys {
			out[k] = tr(ui, "link."+group+"."+k)
		}

		return out
	}
	locales := make([]any, len(ec.Locales))
	for i, l := range ec.Locales {
		locales[i] = l
	}
	for _, kv := range []struct {
		key   string
		value any
	}{
		{"searchEndpoint", c.cfg.AdminPath + linkPageSearchPath},
		{"locales", locales},
		{"defaultLocale", ec.Locale},
		{"labels", strs("types", "page", "external", "email", "phone")},
		{"placeholders", strs("placeholders", "external", "email", "phone")},
		{"errors", strs("errors", "external", "email", "phone", "anchor", "label", "page")},
		{"anchorLabel", tr(ui, "link.anchor")},
		{"anchorPlaceholder", tr(ui, "link.anchor_placeholder")},
		{"pagePlaceholder", tr(ui, "link.page_placeholder")},
		{"pageSearchLabel", tr(ui, "link.page_search")},
		{"pageEmpty", tr(ui, "link.page_empty")},
		{"textLabel", tr(ui, "link.text")},
	} {
		setOption(f, kv.key, kv.value)
	}
	rule := linkShapeRule
	if types := linkTypesOf(f); len(types) > 0 {
		rule += ":" + strings.Join(types, ",")
	}
	if rules, ok := f.(interface{ RuleList() []string }); !ok || !slices.Contains(rules.RuleList(), rule) {
		callFluent(f, "Rules", rule)
	}

	return f
}

// linkTypesOf are the types the field allows (its "types" option); empty is all four.
func linkTypesOf(f admin.Field) []string {
	var out []string
	for _, t := range asList(access(f).Option("types")) {
		if s := asString(t); s != "" {
			out = append(out, s)
		}
	}

	return out
}

// linkShapeCheck is the link_shape rule: null or {} passes; anything else is
// a well-formed link of an allowed type whose page exists, with text of at
// most 255 characters per editor locale.
func (c *CMS) linkShapeCheck(ctx *admin.Ctx, value any, params []string, _ string) (bool, string, error) {
	invalid := func() (bool, string, error) { return false, tr(ctx, "link.invalid"), nil }
	if value == nil {
		return true, "", nil
	}
	if m, ok := value.(map[string]any); ok && len(m) == 0 {
		return true, "", nil
	}
	if l, ok := value.([]any); ok && len(l) == 0 {
		return true, "", nil
	}
	link, ok := ParseLink(value)
	if !ok {
		return invalid()
	}
	if len(params) > 0 && params[0] != "" && !slices.Contains(params, link.Type) {
		return invalid()
	}
	if ok, err := c.linkLabelValid(ctx, value.(map[string]any)["label"]); err != nil || !ok {
		if err != nil {
			return false, "", err
		}

		return invalid()
	}
	if !link.WellFormed() {
		return invalid()
	}
	if link.Type == "page" {
		id, _ := link.PageID()
		n, err := db.Table(tablePages).WhereNull("deleted_at").WhereEq("id", id).Count(ctx)
		if err != nil {
			return false, "", err
		}
		if n == 0 {
			return invalid()
		}
	}

	return true, "", nil
}

// linkLabelValid: no text, one string, or a map of the editor's locales.
func (c *CMS) linkLabelValid(ctx *admin.Ctx, label any) (bool, error) {
	switch v := label.(type) {
	case nil:
		return true, nil
	case string:
		return utf8.RuneCountInString(v) <= linkLabelMax, nil
	case map[string]any:
		ec, err := c.editorContext(ctx)
		if err != nil {
			return false, err
		}
		for locale, text := range v {
			if !slices.Contains(ec.Locales, locale) {
				return false, nil
			}
			if text == nil {
				continue
			}
			s, ok := text.(string)
			if !ok || utf8.RuneCountInString(s) > linkLabelMax {
				return false, nil
			}
		}

		return true, nil
	}

	return false, nil
}

// linkPageSearch is POST {admin}/link/page-search, the relation-search
// protocol: {search} → {options}, {value} → {option}. Drafts are offered (a
// link may target a page about to be published). Admins only.
func (c *CMS) linkPageSearch(r *web.Request) *web.Response {
	userID := auth.ID(r.Context())
	if userID == "" {
		return web.Abort(401)
	}
	if ok, err := c.IsAdmin(r.Context(), userID); err != nil {
		return web.Fail(err)
	} else if !ok {
		return web.Abort(403)
	}
	input, bad := apiInput(r)
	if bad != nil {
		input = map[string]any{}
	}
	languages, err := c.store.languages(r.Context())
	if err != nil {
		return web.Fail(err)
	}
	locale, locales := "", []string{}
	for _, l := range languages {
		if l.IsDefault {
			locale = l.Locale
			locales = append([]string{l.Locale}, locales...)
		} else if l.IsAdminActive {
			locales = append(locales, l.Locale)
		}
	}
	q := db.Table(tablePages).Select("id", "name").WhereNull("deleted_at").OrderBy("sort_order").OrderBy("id")
	if raw, asked := input["value"]; asked {
		value, ok := searchScalar(raw)
		id, isID := positiveID(value)
		if !ok || !isID {
			return web.JSON(map[string]any{"option": nil})
		}
		rows, err := q.WhereEq("id", id).Limit(1).Get[pageNameRow](r.Context())
		if err != nil {
			return web.Fail(err)
		}
		if len(rows) == 0 {
			return web.JSON(map[string]any{"option": nil})
		}

		return web.JSON(map[string]any{"option": linkOption(rows[0], locale, locales)})
	}
	search, ok := searchScalar(input["search"])
	if !ok {
		return web.JSON(map[string]any{"options": []any{}})
	}
	rows, err := q.Get[pageNameRow](r.Context())
	if err != nil {
		return web.Fail(err)
	}
	term := strings.ToLower(strings.TrimSpace(search))
	options := []any{}
	for _, row := range rows {
		if len(options) == linkPageSearchLimit {
			break
		}
		if term == "" || nameHolds(row.names(), locale, term) {
			options = append(options, linkOption(row, locale, locales))
		}
	}

	return web.JSON(map[string]any{"options": options})
}

// searchScalar is the input as text: "" when absent, false for a list or map.
func searchScalar(raw any) (string, bool) {
	switch v := raw.(type) {
	case nil:
		return "", true
	case string:
		return v, true
	case bool:
		if v {
			return "1", true
		}

		return "", true
	case float64:
		return formatNumber(v), true
	case json.Number:
		return v.String(), true
	}

	return "", false
}

// linkOption is {value, label, names}: the label in the default language,
// else the first non-blank name; names per editor locale feed the text
// placeholders.
func linkOption(row pageNameRow, locale string, locales []string) map[string]any {
	names := row.names()
	label := asString(names[locale])
	if strings.TrimSpace(label) == "" {
		label = (&PageRow{RawName: row.RawName}).NameIn("")
	}
	byLocale := map[string]any{}
	for _, l := range locales {
		if s := asString(names[l]); strings.TrimSpace(s) != "" {
			byLocale[l] = s
		}
	}

	return map[string]any{"value": strconv.FormatInt(row.ID, 10), "label": label, "names": byLocale}
}
