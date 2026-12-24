package cms

import (
	"maps"
	"net/http"
	"slices"
	"strings"

	"github.com/DiVotek/tbtop/packages/go/admin"
)

/* Layouts (the shell, the host's) and shared blocks in the API. A layout has
its own values (a footer text, a logo) and areas, each a block list written
whole like a page's. A shared block is one block placed on many pages and
layouts: its data is written once. */

// layoutOwn are the layout's own fields, its block lists left out.
func layoutOwn(s *admin.S, l Layout) []admin.Node {
	var own []admin.Node
	for _, n := range l.Fields(s) {
		if f, ok := n.(admin.Field); ok && f.FieldKind() == BlocksKind {
			continue
		}
		own = append(own, n)
	}

	return own
}

func layoutFields(s *admin.S, own []admin.Node) apiTypeFields {
	fs := formAPIFields(s.Ctx(), own, nil, nil)
	for i, f := range fs {
		if f.label == "" || f.label == f.key {
			fs[i].label = titleCase(f.key)
		}
	}

	return fs
}

// layoutBriefs are describe's layouts: key, label, own fields, areas.
func (a *apiCall) layoutBriefs() []any {
	s := a.s()
	out := []any{}
	for _, key := range a.c.layoutOrder {
		l := a.c.layouts[key]
		names := []any{}
		for _, area := range areas(l) {
			names = append(names, area.name)
		}
		out = append(out, Obj("key", key, "label", hostText(s.Ctx(), l.Label()),
			"fields", briefFields(layoutFields(s, layoutOwn(s, l)), ""), "areas", names))
	}

	return out
}

func (a *apiCall) layoutParam() (string, Layout, *apiAnswer) {
	key := a.param("layout")
	if l, ok := a.c.layouts[key]; ok {
		return key, l, nil
	}

	return "", nil, ptr(apiMessage(404, "No layout ["+key+"]; there are: "+strings.Join(a.c.layoutOrder, ", ")+"."))
}

// layoutRows are the layout's stored rows by slot.
func (a *apiCall) layoutRows() (map[string]LayoutRow, error) {
	rows, err := a.c.store.layouts(a)
	if err != nil {
		return nil, err
	}
	out := map[string]LayoutRow{}
	for _, row := range rows {
		out[row.Slot] = row
	}

	return out, nil
}

// layout is GET layouts/{layout}: its own values and each area's blocks.
func (a *apiCall) layout() (apiAnswer, error) {
	key, l, missing := a.layoutParam()
	if missing != nil {
		return *missing, nil
	}
	rows, err := a.layoutRows()
	if err != nil {
		return apiAnswer{}, err
	}
	s := a.s()
	own := layoutOwn(s, l)
	fs := layoutFields(s, own)
	stored := asMap(decodeJSON(rows[key].RawData))
	values := map[string]any{}
	for _, field := range formFields(own) {
		name := field.FieldName()
		v, ok := stored[name]
		if !ok {
			v = access(field).DefaultValue()
		}
		if f, ok := fs.get(name); ok {
			v = mapLocales(f, v, toWire)
		}
		values[name] = v
	}
	list := Obj()
	for _, area := range areas(l) {
		list.Set(area.name, a.blocksJSON(asList(decodeJSON(rows[areaSlot(key, area.name)].RawContent))))
	}

	return apiJSON(200, Obj("key", key, "label", hostText(s.Ctx(), l.Label()), "fields", briefFields(fs, ""),
		"values", values, "areas", list)), nil
}

// updateLayout is PATCH layouts/{layout} with {values}: only the keys sent change.
func (a *apiCall) updateLayout() (apiAnswer, error) {
	key, l, missing := a.layoutParam()
	if missing != nil {
		return *missing, nil
	}
	s := a.s()
	own := layoutOwn(s, l)
	fs := layoutFields(s, own)
	errs := &apiErrors{}
	unknownKeys(a.input, []string{"values"}, errs)
	sent, present := a.input["values"]
	if !present || isNullish(sent) {
		errs.add("values", msgRequired("values"))
	} else if fitsArrayOf(errs, "values", sent, fs.keys()) && errs.empty() {
		values, err := a.formValues(fs, sent.(map[string]any), "values", errs)
		if err != nil {
			return apiAnswer{}, err
		}
		rows, err := a.layoutRows()
		if err != nil {
			return apiAnswer{}, err
		}
		data := cloneMap(asMap(decodeJSON(rows[key].RawData)))
		if data == nil {
			data = map[string]any{}
		}
		maps.Copy(data, values)
		if errs.empty() {
			if err := a.checkForm(nodeList(own), data, "values", errs); err != nil {
				return apiAnswer{}, err
			}
		}
		if errs.empty() {
			if err := a.c.store.saveLayout(a, key, layoutData, data); err != nil {
				return apiAnswer{}, err
			}

			return a.layout()
		}
	}

	return apiInvalid(errs), nil
}

// putLayoutBlocks is PUT layouts/{layout}/areas/{area}: the area's whole
// block list, as PUT pages/{id}/blocks takes it.
func (a *apiCall) putLayoutBlocks() (apiAnswer, error) {
	key, l, missing := a.layoutParam()
	if missing != nil {
		return *missing, nil
	}
	name := a.param("area")
	var names []string
	for _, area := range areas(l) {
		names = append(names, area.name)
	}
	if !slices.Contains(names, name) {
		return apiMessage(404, "Layout ["+key+"] has no area ["+name+"]; it has: "+strings.Join(names, ", ")+"."), nil
	}
	rows, err := a.layoutRows()
	if err != nil {
		return apiAnswer{}, err
	}
	slot := areaSlot(key, name)
	content, invalid, err := a.blocksInput(asList(decodeJSON(rows[slot].RawContent)))
	if invalid != nil || err != nil {
		return deref(invalid), err
	}
	if err := a.c.store.saveLayout(a, slot, layoutContent, content); err != nil {
		return apiAnswer{}, err
	}

	return apiJSON(http.StatusOK, Obj("layout", key, "area", name, "blocks", a.blocksJSON(content))), nil
}
