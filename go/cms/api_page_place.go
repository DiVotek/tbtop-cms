package cms

import (
	"fmt"
)

/* Where a PATCH puts a page: subtype, parent_id and is_indexable, checked as
the editor's save checks them. Moving a page re-paths it and its subtree, and
the leaf rule applies: a page moved under a category becomes an article, an
article moved to the top a page, as in the editor. */

// pagePlace is the page's type, subtype, parent and indexing after a PATCH.
type pagePlace struct {
	typ       string
	subtype   *string
	parentID  *int64
	indexable bool
	// moved: type, subtype or parent change; indexed: is_indexable was sent.
	moved, indexed bool
}

// placeKeys are the keys a PATCH may send to move a page.
var placeKeys = []string{"subtype", "parent_id", "is_indexable"}

// place reads the place keys of a PATCH of p into errs when wrong.
func (a *apiCall) place(p *PageRow, errs *apiErrors) (pagePlace, error) {
	out := pagePlace{typ: p.Type, subtype: p.Subtype, parentID: p.ParentID, indexable: p.IsIndexable}
	if v, ok := a.input["is_indexable"]; ok {
		if b, isBool := v.(bool); isBool {
			out.indexable, out.indexed = b, true
		} else {
			errs.add("is_indexable", fmt.Sprintf("The %s field must be true or false.", attribute("is_indexable")))
		}
	}
	subValue, subSent := a.input["subtype"]
	parentValue, parentSent := a.input["parent_id"]
	if !subSent && !parentSent {
		return out, nil
	}
	if p.IsSystem {
		for _, key := range []string{"subtype", "parent_id"} {
			if _, sent := a.input[key]; sent {
				errs.add(key, "A system page keeps its place: its "+key+" comes from the site's code.")
			}
		}

		return out, nil
	}
	picked := p.subtype()
	if subSent {
		switch text, isString := subValue.(string); {
		case subValue == nil:
			picked = ""
		case !isString:
			errs.add("subtype", msgNotString("subtype"))

			return out, nil
		default:
			picked = text
		}
	}
	if parentSent {
		switch n, isInt := asInteger(parentValue); {
		case parentValue == nil:
			out.parentID = nil
		case !isInt:
			errs.add("parent_id", msgNotInteger("parent_id"))

			return out, nil
		default:
			out.parentID = &n
		}
	}
	t := a.translate()
	typ, parentID, msg, err := a.c.leafPlace(a, t, p.Type, p.Type, out.parentID)
	if err != nil {
		return out, err
	}
	if msg != "" {
		errs.add("parent_id", msg)

		return out, nil
	}
	out.typ, out.parentID = typ, parentID
	def, err := a.c.defaultSubtype(a, p.Type, typ, parentID, picked)
	if err != nil {
		return out, err
	}
	if def != "" {
		picked = def
	}
	sub, msg := a.c.subtypeValue(t, p, map[string]any{"subtype": picked}, typ)
	if msg == "" && sub == nil && picked != "" && typ == p.Type {
		msg = fmt.Sprintf("Page type [%s] has no subtype [%s].", typ, picked)
	}
	if msg != "" {
		key := "subtype"
		if !subSent {
			key = "parent_id"
		}
		errs.add(key, msg)

		return out, nil
	}
	out.subtype = sub
	moved := placement{
		id: p.ID, typ: typ, parentID: parentID,
		typeChanged: typ != p.Type, parentChanged: !sameID(parentID, p.ParentID),
	}
	if moved.typeChanged || moved.parentChanged {
		msg, err := a.c.checkPlacement(a, t, moved)
		if err != nil {
			return out, err
		}
		if msg != "" {
			errs.add("parent_id", msg)

			return out, nil
		}
	}
	out.moved = moved.typeChanged || moved.parentChanged || p.subtype() != derefString(sub)

	return out, nil
}

// write lays the place over values: the columns that change.
func (pl pagePlace) write(values map[string]any) {
	if pl.moved {
		values["type"], values["subtype"], values["parent_id"] = pl.typ, pl.subtype, pl.parentID
	}
	if pl.indexed {
		values["is_indexable"] = pl.indexable
	}
}
