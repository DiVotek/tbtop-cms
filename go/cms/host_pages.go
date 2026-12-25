package cms

import (
	"context"
	"encoding/json"
	"strconv"
	"strings"
)

/* Page writes for host code (a seeder, an import, a sync job): the same
operations as the pages API and the cms_* MCP tools, run in process with no
token. A page is more than its PageRow: a write here also writes its slugs in
tbtop_page_slugs, a revision, its page references and the audit entry, checks
the type's fields and the blocks' forms, and fires the PageRow model events. */

// HostPages writes pages as the API does; see site.Pages().
type HostPages struct{ c *CMS }

// Pages writes pages from host code with the pages API's rules. Each input is
// the JSON body of the matching API call (README "Pages API"): Create takes
// POST /pages, Update PATCH /pages/{id}, SetBlocks the blocks list of PUT
// /pages/{id}/blocks. A refusal (a field, a block, the place in the tree) is a
// *PageWriteError; the write has no user, as a SourcePages write. It goes to
// the page itself, past Config.Drafts: a draft an editor left stays, and the
// editor warns that the page changed under it.
func (c *CMS) Pages() HostPages { return HostPages{c} }

// SavedPage is a page after a write: what the next write needs, and the whole
// page as the API answers it (translations, slugs, blocks with their ids).
type SavedPage struct {
	ID          int64
	LockVersion int64
	Page        map[string]any
}

// PageWriteError is a write the API would answer with an error (a page's,
// and a layout's, settings group's or entry's from host code): Status is
// that answer's (404 no page, 409 conflict, 422 invalid), Errors the
// messages by input key ("translations.en.slug", "blocks.0.data.title").
type PageWriteError struct {
	Status  int
	Message string
	Errors  map[string][]string
}

// Error names the status and every refused key.
func (e *PageWriteError) Error() string {
	if len(e.Errors) == 0 {
		return "cms: page write refused (" + strconv.Itoa(e.Status) + "): " + e.Message
	}
	var parts []string
	for key, messages := range e.Errors {
		parts = append(parts, key+": "+strings.Join(messages, " "))
	}

	return "cms: page write refused (" + strconv.Itoa(e.Status) + "): " + strings.Join(parts, "; ")
}

// Create makes a draft page from a POST /pages body: type, subtype,
// parent_id, external_id, translations (name, slug, title, …), fields. With
// an external_id a page already holds, it answers that page and writes
// nothing, so a seeder can run again.
func (p HostPages) Create(ctx context.Context, body map[string]any) (SavedPage, error) {
	return p.run(ctx, 0, body, (*apiCall).create)
}

// Update writes only the keys of a PATCH /pages/{id} body.
func (p HostPages) Update(ctx context.Context, id int64, body map[string]any) (SavedPage, error) {
	return p.run(ctx, id, body, (*apiCall).update)
}

// SetBlocks replaces the page's block list, in order: each item is
// {kind, data, active} for a new block or {id, data} to keep one, checked
// against the kind's form.
func (p HostPages) SetBlocks(ctx context.Context, id int64, blocks []any) (SavedPage, error) {
	if blocks == nil {
		blocks = []any{}
	}

	return p.run(ctx, id, map[string]any{"blocks": blocks}, (*apiCall).putBlocks)
}

// Publish publishes a draft: it needs a name in every active locale.
func (p HostPages) Publish(ctx context.Context, id int64) (SavedPage, error) {
	return p.run(ctx, id, map[string]any{}, (*apiCall).publish)
}

func (p HostPages) run(ctx context.Context, id int64, body map[string]any, op func(*apiCall) (apiAnswer, error)) (SavedPage, error) {
	params := map[string]string{}
	if id > 0 {
		params["page"] = strconv.FormatInt(id, 10)
	}
	out, err := p.c.hostCall(ctx, params, body, op)
	if err != nil {
		return SavedPage{}, err
	}
	saved := SavedPage{Page: out}
	saved.ID, _ = asInteger(out["id"])
	saved.LockVersion, _ = asInteger(out["lock_version"])

	return saved, nil
}

// hostCall runs an API operation for host code: no token, no user, the
// route's params given; a refusal is a *PageWriteError.
func (c *CMS) hostCall(ctx context.Context, params map[string]string, body map[string]any, op func(*apiCall) (apiAnswer, error)) (map[string]any, error) {
	languages, err := c.store.languages(ctx)
	if err != nil {
		return nil, err
	}
	input, err := plainJSON(body)
	if err != nil {
		return nil, err
	}
	call := &apiCall{
		Context: actingAs(ctx, "", "host"), c: c, token: &apiToken{access: AccessWrite},
		input: asMap(input), locales: newAPILocales(languages), params: params, host: true,
	}
	answer, err := op(call)
	if err != nil {
		return nil, err
	}
	raw, err := marshal(answer.body)
	if err != nil {
		return nil, err
	}
	var out map[string]any
	if len(raw) > 0 && string(raw) != "null" {
		if err := json.Unmarshal(raw, &out); err != nil {
			return nil, err
		}
	}
	if answer.status >= 400 {
		refusal := &PageWriteError{Status: answer.status, Errors: map[string][]string{}}
		refusal.Message, _ = out["message"].(string)
		for key, list := range asMap(out["errors"]) {
			for _, m := range anyList(list) {
				text, _ := m.(string)
				refusal.Errors[key] = append(refusal.Errors[key], text)
			}
		}

		return nil, refusal
	}

	return out, nil
}

// plainJSON is v as the API's decoder gives it (float64 numbers, []any,
// map[string]any), so host values (int, []string, structs) check alike.
func plainJSON(v map[string]any) (any, error) {
	raw, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	var out any
	err = json.Unmarshal(raw, &out)

	return out, err
}
