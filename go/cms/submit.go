package cms

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"strings"

	"github.com/DiVotek/tbtop/packages/go/admin"
	"go.laravel.com/db"
	fwlang "go.laravel.com/lang"
	"go.laravel.com/queue"
	"go.laravel.com/web"

	"github.com/DiVotek/tbtop-cms/go/cms/lang"
)

/* POST /_cms/forms/{locale}/{page}/{block}: find the form, check it, store it,
hand it to the block. */

// located is a form block found for a submit: its entry and its stored
// values flattened to the submit locale.
type located struct {
	entry *blockEntry
	data  Input
}

// localizeForm runs a submit in the form's language, its refusals included:
// the error answer is written outside Submit, in the request's own locale.
func (c *CMS) localizeForm(r *web.Request, next web.Next) *web.Response {
	locales, err := c.submitLocales(r, r.PathValue("locale"))
	if err != nil {
		return web.Fail(err)
	}

	return next(r.WithContext(fwlang.WithLocale(r, locales.Locale)))
}

// Submit answers a visitor's form submit. The cms registers it with a
// throttle of 10 a minute.
func (c *CMS) Submit(r *web.Request) *web.Response {
	locales, err := c.submitLocales(r, r.PathValue("locale"))
	if err != nil {
		return web.Fail(err)
	}
	pageID, _ := strconv.ParseInt(r.PathValue("page"), 10, 64)
	page, err := c.store.page(r, pageID)
	if err != nil {
		return web.Fail(err)
	}
	if page == nil || !page.IsLive(now(r)) {
		return web.Abort(http.StatusNotFound)
	}
	blockID := r.PathValue("block")
	found, err := c.locate(r, page, blockID, locales)
	if err != nil {
		return web.Fail(err)
	}
	if found == nil {
		return web.Abort(http.StatusNotFound)
	}
	if tripped, err := c.trippedHoneypot(r); err != nil || tripped {
		if err != nil {
			return web.Fail(err)
		}
		// Looks exactly like success, so a bot learns nothing; nothing is kept.
		slog.DebugContext(r, "form.submit.honeypot_tripped", "page", page.ID, "block", blockID)

		return c.back(r)
	}
	sc := &SubmitContext{
		Context: r, Request: r, Locale: locales.Locale, DefaultLocale: locales.Fallback, Page: page,
		c: c, blockID: blockID, kind: found.entry.kind,
	}
	taken := found.entry.form.take(r, sc, found.entry.block, found.data)

	return c.settle(r, sc, taken)
}

// settle is the answer, and the stored row's state, after the block took
// the submission: a saved submission is the visitor's success even when the
// handler failed after the save.
func (c *CMS) settle(r *web.Request, sc *SubmitContext, taken error) *web.Response {
	var failed *handlerError
	if taken != nil && !errors.As(taken, &failed) {
		// Invalid input, a refused Authorize, or an error the cms cannot answer.
		return web.Fail(taken)
	}
	if !sc.saved || sc.savedID == 0 {
		if failed == nil {
			return c.back(r)
		}
		report(r, failed.err, "handling a form submission", "cms.page.id", sc.Page.ID, "cms.block.id", sc.blockID)

		return c.back(r).WithError("form", lang.T(r, sc.Locale, "forms.submit_failed"))
	}
	if failed != nil {
		report(r, failed.err, "handling a saved form submission", "cms.page.id", sc.Page.ID, "cms.block.id", sc.blockID, "cms.submission", sc.savedID)
		message := failed.err.Error()
		err := c.store.updateSubmissions(r, []int64{sc.savedID}, db.Values{"status": SubmissionFailed, "error": message})
		if err != nil {
			return web.Fail(err)
		}

		return c.back(r)
	}
	if err := c.store.updateSubmissions(r, []int64{sc.savedID}, db.Values{"handled_at": now(r)}); err != nil {
		return web.Fail(err)
	}
	id := sc.savedID
	if _, err := queue.Dispatch(r, DeliverSubmission{ID: id}); err != nil {
		// The row stays pending: once stale, the inbox retries it.
		report(r, err, "queueing a submission's notifications", "cms.submission", id)
	}
	c.trackLead(r, sc)

	return c.back(r)
}

// back is the redirect to the form: the referring page, else the site's root )
// falls back to url('/').
func (c *CMS) back(r *web.Request) *web.Response {
	res := web.Back()
	if r.Header.Get("Referer") == "" {
		res = web.Redirect(c.absolute("/"))
	}

	return res.WithHeader("Content-Type", "text/html; charset=utf-8")
}

// submitLocales are the submit's locale (the default one when it is not a
// frontend locale) and its fallback.
func (c *CMS) submitLocales(ctx context.Context, locale string) (Locales, error) {
	languages, err := c.store.languages(ctx)
	if err != nil {
		return Locales{}, err
	}
	out := Locales{}
	active := false
	for _, l := range languages {
		out.All = append(out.All, l.Locale)
		if l.IsDefault {
			out.Fallback = l.Locale
		}
		if l.IsFrontendActive && l.Locale == locale {
			active = true
		}
	}
	out.Locale = out.Fallback
	if active {
		out.Locale = locale
	}

	return out, nil
}

// locate finds the active form block of blockID: the page's own blocks
// first, then the layouts' block areas, then a named form of that name. A shared row reads its shared block's
// values; inactive rows and blocks that are not forms do not count.
func (c *CMS) locate(ctx context.Context, page *PageRow, blockID string, locales Locales) (*located, error) {
	raw := findBlock(c.renderedContent(page), blockID)
	if raw == nil {
		layouts, err := c.store.layouts(ctx)
		if err != nil {
			return nil, err
		}
		for _, l := range layouts {
			if raw = findBlock(asList(decodeJSON(l.RawContent)), blockID); raw != nil {
				break
			}
		}
	}
	if raw == nil {
		// No row of that id: a named form, with no editor values.
		if entry, ok := c.namedForms[blockID]; ok {
			return &located{entry: entry, data: Input{}}, nil
		}

		return nil, nil
	}
	kind := asString(raw["kind"])
	entry, ok := c.blocks[kind]
	if !ok || entry.form == nil {
		return nil, nil
	}
	data := asMap(raw["data"])
	if ref, ok := sharedRef(raw); ok {
		shared, err := c.store.sharedBlock(ctx, ref)
		if err != nil {
			return nil, err
		}
		if shared == nil || shared.Kind != kind {
			return nil, nil
		}
		data = shared.Data()
	}
	if data == nil {
		data = map[string]any{}
	}
	nodes := entry.fields(admin.NewS(nil))

	return &located{entry: entry, data: Input(locales.Flatten(data, translatablePaths(nodes)))}, nil
}

// findBlock is the active row of id in a block list.
func findBlock(content []any, id string) map[string]any {
	for _, item := range content {
		raw := asMap(item)
		if raw != nil && asString(raw["id"]) == id && raw["active"] != false {
			return raw
		}
	}

	return nil
}

// trippedHoneypot is a submit whose honeypot field is filled.
func (c *CMS) trippedHoneypot(r *web.Request) (bool, error) {
	field := c.cfg.Forms.honeypot()
	if field == "" {
		return false, nil
	}
	all := map[string]any{}
	if err := r.BindInto(&all); err != nil {
		return false, err
	}
	switch v := all[field].(type) {
	case nil:
		return false, nil
	case string:
		return strings.TrimSpace(v) != "", nil
	}

	return true, nil
}

// SubmissionLabels are the submitted fields' labels in locale from the block
// that took the submission; empty when the page or the block is gone.
func (c *CMS) SubmissionLabels(ctx context.Context, row *SubmissionRow, locale string) ([]FieldLabel, error) {
	if name, ok := strings.CutPrefix(row.Kind, siteFormPrefix); ok && c.cfg.SiteCode.Enabled {
		return c.siteFormLabels(ctx, name, locale)
	}
	if row.PageID == nil {
		return nil, nil
	}
	page, err := c.store.page(ctx, *row.PageID)
	if err != nil || page == nil {
		return nil, err
	}
	locales, err := c.submitLocales(ctx, locale)
	if err != nil {
		return nil, err
	}
	locales.Locale = locale
	found, err := c.locate(ctx, page, row.BlockID, locales)
	if err != nil || found == nil {
		return nil, err
	}
	labeler, ok := found.entry.block.(FieldLabeler)
	if !ok {
		return nil, nil
	}

	return labeler.FieldLabels(ctx, found.data, locale), nil
}
