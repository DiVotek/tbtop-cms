package cms

import (
	"fmt"
	"net/http"
	"strings"
	"unicode/utf8"
)

// sharedJSON is a shared block as the API gives it; data only when withData.
func (a *apiCall) sharedJSON(b SharedBlockRow, uses int, withData bool) *Object {
	out := Obj("id", b.ID, "kind", b.Kind, "name", b.Name, "uses", uses, "lock_version", b.LockVersion)
	if withData {
		data := b.Data()
		if fields, ok := a.c.apiBlockFields(a.s(), b.Kind); ok {
			data = fields.present(data)
		}
		out.Set("data", data)
	}

	return out
}

// sharedBlocks is GET shared-blocks: every shared block with how many places
// use it, without data.
func (a *apiCall) sharedBlocks() (apiAnswer, error) {
	rows, err := a.c.store.sharedBlocks(a)
	if err != nil {
		return apiAnswer{}, err
	}
	placements, err := a.c.store.sharedPlacements(a)
	if err != nil {
		return apiAnswer{}, err
	}
	uses := usageCounts(placements)
	data := make([]any, len(rows))
	for i, b := range rows {
		data[i] = a.sharedJSON(b, uses[b.ID], false)
	}

	return apiJSON(200, Obj("data", data)), nil
}

func (a *apiCall) heldShared() (*SharedBlockRow, *apiAnswer, error) {
	id, ok := a.pathID("id")
	if !ok {
		return nil, ptr(apiMessage(404, "No such shared block.")), nil
	}
	b, err := a.c.store.sharedBlock(a, id)
	if err != nil || b == nil {
		return nil, ptr(apiMessage(404, "No such shared block.")), err
	}

	return b, nil, nil
}

// sharedBlock is GET shared-blocks/{id}: the block with its data.
func (a *apiCall) sharedBlock() (apiAnswer, error) {
	b, missing, err := a.heldShared()
	if missing != nil || err != nil {
		return deref(missing), err
	}
	placements, err := a.c.store.sharedPlacements(a)
	if err != nil {
		return apiAnswer{}, err
	}
	answer := apiJSON(200, a.sharedJSON(*b, usageCounts(placements)[b.ID], true))
	answer.etag = pageETag(b.LockVersion)

	return answer, nil
}

// sharedInput checks {name, data} for a block of kind holding stored: the
// name and data to save, or 422.
func (a *apiCall) sharedInput(kind, name string, stored map[string]any, accepted []string) (string, map[string]any, *apiAnswer, error) {
	errs := &apiErrors{}
	unknownKeys(a.input, accepted, errs)
	if v, ok := a.input["name"]; ok || name == "" {
		text, isText := v.(string)
		name = strings.TrimSpace(text)
		switch {
		case name == "":
			errs.add("name", msgRequired("name"))
		case !isText:
			errs.add("name", msgNotString("name"))
		case utf8.RuneCountInString(name) > 255:
			errs.add("name", msgMax("name", 255))
		}
	}
	fields, registered := a.c.apiBlockFields(a.s(), kind)
	if !registered {
		if _, has := a.input["data"]; has {
			errs.add("data", "A block of a kind the site no longer has keeps its stored values.")
		}

		return name, stored, invalidOr(errs), nil
	}
	row := map[string]any{"kind": kind, "active": true, "data": cloneMap(stored)}
	item := a.inlineBlock(map[string]any{"data": a.input["data"]}, "", row, fields, errs)
	if !errs.empty() || item == nil {
		return "", nil, ptr(apiInvalid(errs)), nil
	}
	if err := a.importURLs(item.fields, item.values, "data", errs); err != nil {
		return "", nil, nil, err
	}
	if !errs.empty() {
		return "", nil, ptr(apiInvalid(errs)), nil
	}

	return name, item.fields.overlay(item.stored, item.values), nil, nil
}

func invalidOr(errs *apiErrors) *apiAnswer {
	if errs.empty() {
		return nil
	}

	return ptr(apiInvalid(errs))
}

// createShared is POST shared-blocks: {kind, name, data}.
func (a *apiCall) createShared() (apiAnswer, error) {
	kind, _ := a.input["kind"].(string)
	if _, ok := a.c.blockMap()[kind]; !ok {
		errs := &apiErrors{}
		if kind == "" {
			errs.add("kind", msgRequired("kind"))
		} else {
			errs.add("kind", fmt.Sprintf("Block kind [%s] is not registered.", kind))
		}

		return apiInvalid(errs), nil
	}
	name, data, invalid, err := a.sharedInput(kind, "", nil, []string{"kind", "name", "data"})
	if invalid != nil || err != nil {
		return deref(invalid), err
	}
	id, err := a.c.store.insertSharedBlock(a, name, kind, data)
	if err != nil {
		return apiAnswer{}, err
	}
	a.params = map[string]string{"id": fmt.Sprint(id)}
	answer, err := a.sharedBlock()
	answer.status = http.StatusCreated

	return answer, err
}

// updateShared is PATCH shared-blocks/{id}: {name, data}, only what is sent;
// every page and layout that places it shows the change.
func (a *apiCall) updateShared() (apiAnswer, error) {
	b, missing, err := a.heldShared()
	if missing != nil || err != nil {
		return deref(missing), err
	}
	want, ok := a.ifMatch()
	if !ok {
		return apiMessage(400, "The If-Match header must be the ETag of the shared block."), nil
	}
	if want >= 0 && want != b.LockVersion {
		return staleAnswer(b.LockVersion), nil
	}
	name, data, invalid, err := a.sharedInput(b.Kind, b.Name, b.Data(), []string{"name", "data"})
	if invalid != nil || err != nil {
		return deref(invalid), err
	}
	saved, err := a.c.store.updateSharedBlock(a, b.ID, b.LockVersion, name, data)
	if err != nil {
		return apiAnswer{}, err
	}
	if !saved {
		return staleAnswer(b.LockVersion + 1), nil
	}

	return a.sharedBlock()
}

// deleteShared is DELETE shared-blocks/{id}: refused while placed anywhere.
func (a *apiCall) deleteShared() (apiAnswer, error) {
	b, missing, err := a.heldShared()
	if missing != nil || err != nil {
		return deref(missing), err
	}
	placements, err := a.c.store.sharedPlacements(a)
	if err != nil {
		return apiAnswer{}, err
	}
	if uses := usageCounts(placements)[b.ID]; uses > 0 {
		return apiMessage(409, fmt.Sprintf("The shared block is placed in %d places: remove it from them first.", uses)), nil
	}
	if err := a.c.store.deleteSharedBlock(a, b.ID); err != nil {
		return apiAnswer{}, err
	}

	return apiAnswer{status: http.StatusNoContent}, nil
}

// sharedOrList is the MCP read: every shared block, or one with its data.
func (a *apiCall) sharedOrList() (apiAnswer, error) {
	if a.param("id") == "" {
		return a.sharedBlocks()
	}

	return a.sharedBlock()
}

// saveShared is the MCP write: create without id, else change it.
func (a *apiCall) saveShared() (apiAnswer, error) {
	if a.param("id") == "" {
		return a.createShared()
	}

	return a.updateShared()
}
