package cms

import (
	"context"
	"slices"

	"github.com/DiVotek/tbtop/packages/go/admin"
)

/* Subtypes in the admin, PHP PageForm::subtypeField, PageEditTypeFields and
PageFormAttributes::subtypeAttribute. The General tab has a section of the
base type's fields, then one of the stored subtype's: base fields are renamed
field_{name}, a subtype's field_{subtype}__{name}, and a name the subtype
declares again is the subtype's. PHP also renders every other subtype's
section, hidden until picked; the Go admin cannot swap a field's required
rule for required_if, so another subtype's fields appear once its pick is
saved. */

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

// typeSections are the page's base type, then its stored subtype.
func (c *CMS) typeSections(page *PageRow) []typeSection {
	var out []typeSection
	for _, e := range c.typesOf(page) {
		sub := ""
		if e.isSubtype() {
			sub = e.key
		}
		out = append(out, typeSection{entry: e, subtype: sub})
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

// typeFieldNodes are the General tab's type sections: base fields a subtype
// declares again are left to the subtype's section.
func (c *CMS) typeFieldNodes(s *admin.S, ctx *admin.Ctx, page *PageRow, ec *EditorContext) []admin.Node {
	sections := c.typeSections(page)
	var redeclared []string
	if len(sections) > 1 {
		redeclared = fieldNamesOf(sections[1].entry.pageType.Fields(admin.NewS(nil)))
	}
	// A page's own pages fields leave the page out (PHP PageEditTypeFields).
	own := *ec
	own.pageID = page.ID
	var out []admin.Node
	for _, sec := range sections {
		nodes := sec.entry.pageType.Fields(s)
		if sec.subtype == "" && len(redeclared) > 0 {
			nodes = withoutFields(nodes, redeclared)
		}
		if len(formFields(nodes)) == 0 {
			continue
		}
		sub := sec.subtype
		nodes = c.renamedForm(nodes, func(name string) string { return typeInputName(sub, name) }, &own)
		section := s.Section(nodes...).Title(c.typeLabel(ctx, sec.entry.key))
		if sub != "" {
			section = section.HiddenIf(admin.CondNeq("subtype", sub))
		}
		out = append(out, section)
	}

	return out
}

// withoutFields drops the top-level fields named in names.
func withoutFields(nodes []admin.Node, names []string) []admin.Node {
	return slices.DeleteFunc(slices.Clone(nodes), func(n admin.Node) bool {
		f, ok := n.(admin.Field)

		return ok && slices.Contains(names, f.FieldName())
	})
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
