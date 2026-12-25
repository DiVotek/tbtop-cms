package cms

import (
	"context"
	"errors"
	"time"

	"go.laravel.com/db"
)

/* The pages API over drafts (Config.Drafts): a write of a page the site shows
fills its draft unless it says "publish": true, a read answers with the draft
over the page and "draft": true (?live=1: the page as the site shows it), and
publish puts the draft on the site. Host code (site.Pages()) writes and reads
the page itself. */

// asksLive reports a read of the page as the site shows it: live=1.
func (a *apiCall) asksLive() bool { return a.input["live"] != nil && truthy(a.input["live"]) }

// target is stored page p as the call reads and writes it.
func (a *apiCall) target(p *PageRow) (blockTarget, error) {
	if a.host {
		return blockTarget{page: p, live: p}, nil
	}

	return a.c.pageTarget(a, p)
}

// open is the page the route names with its draft over it.
func (a *apiCall) open() (blockTarget, *apiAnswer, error) {
	p, refused, err := a.find()
	if refused != nil || err != nil {
		return blockTarget{}, refused, err
	}
	t, err := a.target(p)

	return t, nil, err
}

// openRead is open for a read, which live=1 turns to the page alone.
func (a *apiCall) openRead() (blockTarget, *apiAnswer, error) {
	t, refused, err := a.open()
	if a.asksLive() {
		t.page = t.live
	}

	return t, refused, err
}

// targets are rows for a list, each with its draft over it but for live=1.
func (a *apiCall) targets(rows []PageRow) ([]blockTarget, error) {
	drafts := map[int64]*pageDraft{}
	if a.c.cfg.Drafts && !a.host && len(rows) > 0 {
		ids := make([]any, len(rows))
		for i := range rows {
			ids[i] = rows[i].ID
		}
		found, err := db.Table(tablePageDrafts).WhereIn("page_id", ids).Get[pageDraft](a)
		if err != nil {
			return nil, err
		}
		for i := range found {
			drafts[found[i].PageID] = &found[i]
		}
	}
	out := make([]blockTarget, len(rows))
	for i := range rows {
		t, err := a.c.targetOf(a, &rows[i], drafts[rows[i].ID])
		if err != nil {
			return nil, err
		}
		if a.asksLive() {
			t.page = t.live
		}
		out[i] = t
	}

	return out, nil
}

// takePublish takes "publish" out of a page write's input: true sends the
// write, and the draft it lies over, to the site at once.
func (a *apiCall) takePublish(t blockTarget, errs *apiErrors) bool {
	v, sent := a.input["publish"]
	if !sent || !a.c.cfg.Drafts || a.host {
		return false
	}
	delete(a.input, "publish")
	publish, ok := v.(bool)
	if !ok {
		errs.add("publish", "The publish field must be true or false.")
	}
	if publish && t.live.Status != "published" {
		errs.add("publish", "The page is not published: save it, then publish it.")
	}

	return publish
}

// writeTarget writes values, laid over t.page, where t's edits go: to its
// draft, or with publish (and on a page without drafts) to the page itself,
// the rest of the draft with them.
func (a *apiCall) writeTarget(t blockTarget, values db.Values, expected int64, slugs map[string]string, publish bool) (apiAnswer, error) {
	if !t.drafting {
		return a.writePage(t.live, values, expected, slugs)
	}
	if !publish {
		return a.writeDraft(t, values, expected, slugs)
	}
	next, _, err := pageAfter(t.page, values)
	if err != nil {
		return apiAnswer{}, err
	}
	var errs apiErrors
	problems, err := a.gate().problems(goingLive{draft: t.draft, live: t.live, next: next, at: now(a)})
	if err != nil {
		return apiAnswer{}, err
	}
	if a.refuseProblems(problems, &errs); !errs.empty() {
		return apiInvalid(&errs), nil
	}

	return a.publishDraft(t, values, expected, slugs)
}

// publishDraft writes t's draft with values over it to the page and drops it.
func (a *apiCall) publishDraft(t blockTarget, values db.Values, expected int64, slugs map[string]string) (apiAnswer, error) {
	all, allSlugs := t.draft.values(), t.draft.slugs()
	for column, v := range values {
		all[column] = v
	}
	for locale, slug := range slugs {
		allSlugs[locale] = slug
	}

	err := a.c.publishDraft(a, t.live, all, allSlugs, expected, a.token.userID)
	if errors.Is(err, errPageConflict) {
		return a.staleNow(t.live.ID)
	}
	if errors.Is(err, errPageCycle) {
		return a.cycleRefusal(), nil
	}
	if err != nil {
		return apiAnswer{}, err
	}
	p, err := a.c.store.page(a, t.live.ID)
	if err != nil || p == nil {
		return apiNoPage(), err
	}

	return a.pageAnswer(200, p)
}

// writeDraft writes values to t's draft. external_id is the client's own key
// to the page, not its content: it is written to the page at once.
func (a *apiCall) writeDraft(t blockTarget, values db.Values, expected int64, slugs map[string]string) (apiAnswer, error) {
	next, _, err := pageAfter(t.page, values)
	if err != nil {
		return apiAnswer{}, err
	}
	var answer apiAnswer
	err = db.Transaction(a, func(ctx context.Context) error {
		in := *a
		in.Context = ctx
		live := t.live
		if id, sent := values["external_id"]; sent {
			key := db.Values{"external_id": id}
			if pageWriteChanges(live, key) {
				written, err := a.c.store.updatePageIf(ctx, live.ID, key, a.token.userID, live.LockVersion)
				if err != nil {
					return err
				}
				if !written {
					return errPageConflict
				}
				if live, err = a.c.store.page(ctx, live.ID); err != nil {
					return err
				}
				if live == nil {
					return errPageConflict
				}
			}
		}
		if err := a.c.saveDraft(ctx, live, draftSave{next: next, slugs: slugs, userID: a.token.userID}); err != nil {
			return err
		}
		stored, err := a.c.store.page(ctx, live.ID)
		if err != nil {
			return err
		}
		if stored == nil {
			return errPageConflict
		}
		answer, err = in.pageAnswer(200, stored)

		return err
	})
	if errors.Is(err, errPageConflict) {
		return a.staleNow(t.live.ID)
	}

	return answer, err
}

// unlessOverwrite is d for the publish check, nil when the call sends
// "overwrite": true: it knows that the page changed under its draft.
func (a *apiCall) unlessOverwrite(d *pageDraft) *pageDraft {
	if a.input["overwrite"] == true {
		return nil
	}

	return d
}

// refuseProblems puts problems into errs.
func (a *apiCall) refuseProblems(problems []draftProblem, errs *apiErrors) {
	for _, p := range problems {
		if p.Key == "moved_under" {
			errs.add(p.field, `The page on the site changed after its draft was saved, and publishing would write over that change. Read the page with live=1, then publish it with "overwrite": true.`)

			continue
		}
		errs.add(p.field, p.text(a, "en"))
	}
}

// schedule is POST /pages/{id}/publish with publish_at: when t's draft
// publishes itself, null for never.
func (a *apiCall) schedule(t blockTarget) (apiAnswer, error) {
	var errs apiErrors
	if !a.c.cfg.Drafts || a.host {
		errs.add("publish_at", "The API does not accept publish_at: the site keeps no drafts.")

		return apiInvalid(&errs), nil
	}
	if refusal, _ := a.guard(t.live); refusal != nil {
		return *refusal, nil
	}
	if t.draft == nil {
		return apiMessage(409, "The page has no edits to schedule. To schedule a page that is not published yet, send published_at."), nil
	}
	var at *time.Time
	if v := a.input["publish_at"]; !isNullish(v) {
		text, _ := v.(string)
		parsed, ok := parseAPIDate(text, true)
		switch {
		case !ok:
			errs.add("publish_at", msgNotDate("publish_at"))
		case !parsed.After(now(a)):
			errs.add("publish_at", "publish_at must be in the future: leave it out to publish now.")
		}
		at = &parsed
		problems, err := a.gate().problems(goingLive{draft: a.unlessOverwrite(t.draft), live: t.live, next: t.page, at: parsed})
		if err != nil {
			return apiAnswer{}, err
		}
		a.refuseProblems(problems, &errs)
	}
	if !errs.empty() {
		return apiInvalid(&errs), nil
	}
	err := a.c.scheduleDraft(a, t.live, at)
	if errors.Is(err, errPageConflict) {
		return a.staleNow(t.live.ID)
	}
	if err != nil {
		return apiAnswer{}, err
	}
	p, err := a.c.store.page(a, t.live.ID)
	if err != nil || p == nil {
		return apiNoPage(), err
	}

	return a.pageAnswer(200, p)
}
