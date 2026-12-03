package cms

import (
	"context"
	"slices"
	"strings"

	"github.com/DiVotek/tbtop/packages/go/admin"
)

/* Subtypes in the admin, PHP PageForm::subtypeField, PageEditTypeFields and
PageFormAttributes::subtypeAttribute. The General tab has a section of the
base type's fields, then one per subtype of it, each shown only while its
subtype is picked, so picking another subtype shows its fields before a save.
Base fields are renamed field_{name}, a subtype's field_{subtype}__{name}. A
subtype section's required is required_if:subtype,{key}, since a hidden
section must not block a save. A base field a subtype declares again yields
to it while that subtype is picked: hidden and required_unless that subtype
(PHP excludes it with exclude_if, which laravel-go lacks; the save reads the
subtype's input for that name either way). */

// createSubtypePrefix names the create modal's per-base subtype selects.
const createSubtypePrefix = "subtype_"

// subtypeChoices are the subtypes of base after a "none" entry ("" is the
// plain base); none when base has no subtypes.
func (c *CMS) subtypeChoices(ctx *admin.Ctx, base string) []admin.Choice {
	subs := c.subtypesOf(base)
	if len(subs) == 0 {
		return nil
	}
	out := []admin.Choice{admin.Opt("", tr(ctx, "pages.fields.subtype_none"))}
	for _, e := range subs {
		out = append(out, admin.Opt(e.key, c.typeLabel(ctx, e.key)))
	}

	return out
}

// subtypeSelect is the "Subtype" select of pages of base, named name; nil
// when base has none. Hidden once "Type" is another base; the editor's
// (stored) stays until cleared, as a retype must clear it first.
func (c *CMS) subtypeSelect(s *admin.S, ctx *admin.Ctx, base, name string, stored bool) admin.Node {
	choices := c.subtypeChoices(ctx, base)
	if choices == nil {
		return nil
	}
	hidden := admin.CondNeq("type", base)
	if stored {
		hidden = admin.CondAll(hidden, admin.CondEmpty(name))
	}

	return s.Select(name).Label(tr(ctx, "pages.fields.subtype")).Options(choices...).Default("").HiddenIf(hidden)
}

// typeSection is one section of type fields: the type and, for a subtype,
// the key that picks it ("" for the base).
type typeSection struct {
	entry   *pageTypeEntry
	subtype string
}

// typeSections are the page's base type, then each subtype of it, plus the
// stored subtype when it is registered under another base.
func (c *CMS) typeSections(page *PageRow) []typeSection {
	var out []typeSection
	base, ok := c.pageTypes[page.Type]
	if ok {
		out = append(out, typeSection{entry: base})
		for _, e := range c.subtypesOf(page.Type) {
			out = append(out, typeSection{entry: e, subtype: e.key})
		}
	}
	if sub := page.subtype(); sub != "" {
		if e, ok := c.pageTypes[sub]; ok && !slices.ContainsFunc(out, func(t typeSection) bool { return t.subtype == sub }) {
			out = append(out, typeSection{entry: e, subtype: sub})
		}
	}

	return out
}

func typeInputName(subtype, name string) string {
	if subtype == "" {
		return typeFieldPrefix + name
	}

	return typeFieldPrefix + subtype + "__" + name
}

func fieldNamesOf(nodes []admin.Node) []string {
	var out []string
	for _, f := range formFields(nodes) {
		out = append(out, f.FieldName())
	}

	return out
}

// typeFieldNodes are the General tab's type sections.
func (c *CMS) typeFieldNodes(s *admin.S, ctx *admin.Ctx, page *PageRow, ec *EditorContext) []admin.Node {
	sections := c.typeSections(page)
	redeclaredBy := redeclaredBy(sections)
	// A page's own pages fields leave the page out (PHP PageEditTypeFields).
	own := *ec
	own.pageID = page.ID
	var out []admin.Node
	for _, sec := range sections {
		nodes := sec.entry.pageType.Fields(s)
		if len(formFields(nodes)) == 0 {
			continue
		}
		sub := sec.subtype
		nodes = c.renamedForm(nodes, func(name string) string { return typeInputName(sub, name) }, &own)
		if sub != "" {
			nodes = gateRequired(nodes, "required_if:subtype,"+sub)
		} else {
			nodes = yieldToSubtypes(s, nodes, redeclaredBy)
		}
		section := s.Section(nodes...).Title(c.typeLabel(ctx, sec.entry.key))
		if sub != "" {
			section = section.HiddenIf(admin.CondNeq("subtype", sub))
		}
		out = append(out, section)
	}

	return out
}

// redeclaredBy maps a base field's name to the subtypes that declare it again.
func redeclaredBy(sections []typeSection) map[string][]string {
	out := map[string][]string{}
	if len(sections) == 0 || sections[0].subtype != "" {
		return out
	}
	base := fieldNamesOf(sections[0].entry.pageType.Fields(admin.NewS(nil)))
	for _, sec := range sections[1:] {
		for _, name := range fieldNamesOf(sec.entry.pageType.Fields(admin.NewS(nil))) {
			if slices.Contains(base, name) {
				out[name] = append(out[name], sec.subtype)
			}
		}
	}

	return out
}

// gateRequired swaps every required rule of nodes' fields, repeater rows
// included, for rule.
func gateRequired(nodes []admin.Node, rule string) []admin.Node {
	return admin.ReplaceFields(nodes, func(f admin.Field) admin.Field {
		return admin.ReplaceRules(f, func(rules []string) []string {
			gated := false
			for i, r := range rules {
				if r == "required" {
					rules[i], gated = rule, true
				}
			}
			// A hidden field sends null: nullable lets its other rules (a
			// select's option list, string, email) skip it while the
			// condition is off; required_if still refuses null when it is on.
			if gated && !slices.Contains(rules, "nullable") {
				rules = append([]string{"nullable"}, rules...)
			}

			return rules
		})
	})
}

// yieldToSubtypes hides each renamed base field that subtypes declare again
// while one of them is picked, and requires it only otherwise.
func yieldToSubtypes(s *admin.S, nodes []admin.Node, redeclaredBy map[string][]string) []admin.Node {
	out := make([]admin.Node, len(nodes))
	for i, n := range nodes {
		out[i] = n
		f, ok := n.(admin.Field)
		if !ok {
			continue
		}
		subs := redeclaredBy[strings.TrimPrefix(f.FieldName(), typeFieldPrefix)]
		if len(subs) == 0 {
			continue
		}
		values := make([]any, len(subs))
		for j, sub := range subs {
			values[j] = sub
		}
		gated := gateRequired([]admin.Node{n}, "required_unless:subtype,"+strings.Join(subs, ","))
		out[i] = s.Stack(gated...).HiddenIf(admin.CondIn("subtype", values...))
	}

	return out
}

// typeFieldRecord are the stored type values under their input names.
func (c *CMS) typeFieldRecord(page *PageRow) map[string]any {
	stored := page.Fields()
	out := map[string]any{}
	for _, sec := range c.typeSections(page) {
		for _, f := range formFields(sec.entry.pageType.Fields(admin.NewS(nil))) {
			value, ok := stored[f.FieldName()]
			// A multiple field never saved starts as an empty list, not null,
			// which its array rule refuses.
			if (!ok || value == nil) && infoOf(f, false).multiple {
				value = []any{}
			}
			out[typeInputName(sec.subtype, f.FieldName())] = value
		}
	}

	return out
}

// foldTypeFields lays the submitted base values and the picked subtype's over
// the stored fields; a key the form does not own (an earlier subtype's) stays.
func (c *CMS) foldTypeFields(form map[string]any, page *PageRow) map[string]any {
	fields := cloneMap(page.Fields())
	picked := page.subtype()
	if v, ok := form["subtype"]; ok {
		picked = asString(v)
	}
	inputs := map[string]string{}
	var order []string
	for _, sec := range c.typeSections(page) {
		if sec.subtype != "" && sec.subtype != picked {
			continue
		}
		for _, name := range fieldNamesOf(sec.entry.pageType.Fields(admin.NewS(nil))) {
			if _, seen := inputs[name]; !seen {
				order = append(order, name)
			}
			inputs[name] = typeInputName(sec.subtype, name)
		}
	}
	for _, name := range order {
		if v, ok := form[inputs[name]]; ok {
			fields[name] = v
		}
	}

	return fields
}

// subtypeValue is the subtype a save writes for typ, PHP subtypeAttribute:
// a missing key keeps the stored one; the value must be one of typ's
// subtypes, or the page's own stored one while the type is kept. A retype
// that would leave the stored subtype behind is refused; any other misfit is
// dropped on a retype and refused otherwise. stored is nil for a new page.
func (c *CMS) subtypeValue(t translate, stored *PageRow, form map[string]any, typ string) (*string, string) {
	storedSub, storedType := "", ""
	if stored != nil {
		storedSub, storedType = stored.subtype(), stored.Type
	}
	value := storedSub
	if v, ok := form["subtype"]; ok {
		value = asString(v)
	}
	if value == "" {
		return nil, ""
	}
	kept := stored != nil && storedType == typ
	for _, e := range c.subtypesOf(typ) {
		if e.key == value {
			return &value, ""
		}
	}
	if kept && value == storedSub {
		return &value, ""
	}
	if stored != nil && !kept && value == storedSub {
		return nil, t("pages.validation.type_change_subtype", "subtype", storedSub)
	}
	if !kept {
		return nil, ""
	}

	return nil, t("pages.validation.subtype_invalid", "subtype", value, "type", typ)
}

// defaultSubtype is the subtype an article gets from its category's
// ChildSubtype when it arrives there without one: on create, or when a page
// becomes an article. An existing article keeps what it has.
func (c *CMS) defaultSubtype(ctx context.Context, storedType, typ string, parentID *int64, picked string) (string, error) {
	if typ != leafArticle || storedType == leafArticle || parentID == nil || picked != "" {
		return "", nil
	}
	parent, err := c.store.page(ctx, *parentID)
	if err != nil || parent == nil {
		return "", err
	}
	declared := ""
	for _, e := range c.typesOf(parent) {
		if d, ok := e.pageType.(ChildSubtyped); ok && d.ChildSubtype() != "" {
			declared = d.ChildSubtype()
		}
	}
	for _, e := range c.subtypesOf(leafArticle) {
		if e.key == declared {
			return declared, nil
		}
	}

	return "", nil
}

// createSettings are the create modal's type, a subtype select per base that
// has subtypes (a single select cannot swap its options when "Type"
// changes) and the category.
func (c *CMS) createSettings(s *admin.S, ctx *admin.Ctx) []admin.Node {
	out := []admin.Node{
		s.Select("type").Label(tr(ctx, "pages.fields.type")).Required().Options(c.typeChoices(ctx)...).Default(BasicPage{}.Key()),
	}
	for _, base := range c.baseTypeOrder() {
		if sel := c.subtypeSelect(s, ctx, base, createSubtypePrefix+base, false); sel != nil {
			out = append(out, sel)
		}
	}

	return append(out, c.createParentPicker(s, ctx))
}

// createPlace is a new page's type, parent and subtype from the create form;
// a refusal says why it is refused, under which field.
func (c *CMS) createPlace(ctx context.Context, t translate, form map[string]any) (string, *int64, *string, refusal, error) {
	typ, parent, msg, err := c.leafPlace(ctx, t, "", asString(form["type"]), optionalID(form["parent_id"]))
	if msg != "" || err != nil {
		return "", nil, nil, refuse("parent_id", msg), err
	}
	picked := asString(form[createSubtypePrefix+typ])
	def, err := c.defaultSubtype(ctx, "", typ, parent, picked)
	if err != nil {
		return "", nil, nil, refusal{}, err
	}
	if def != "" {
		picked = def
	}
	sub, msg := c.subtypeValue(t, nil, map[string]any{"subtype": picked}, typ)

	return typ, parent, sub, refuse(createSubtypePrefix+typ, msg), nil
}
