package cms

import (
	"context"
	"fmt"
	"strings"

	"github.com/DiVotek/tbtop/packages/go/admin"
)

/* What keeps a page from going live: asked by the API and MCP, by a scheduled
draft when it is set and when its time comes, and by the editor, which shows
it above the form. */

// publishGate asks it of the site's locales, in locale's words.
type publishGate struct {
	context.Context
	c       *CMS
	locales apiLocales
	locale  string
}

// publishGate is the check outside an API call.
func (c *CMS) publishGate(ctx context.Context) (publishGate, error) {
	languages, err := c.store.languages(ctx)

	return publishGate{ctx, c, newAPILocales(languages), c.defaultUILocale()}, err
}

func (a *apiCall) gate() publishGate { return publishGate{a, a.c, a.locales, a.c.defaultUILocale()} }

// s builds forms as the panel does, for the site's languages.
func (k publishGate) s() *admin.S {
	ctx := admin.NewCtx(k)
	ctx.Locale = k.locale
	// A form's translatable rules (required in the default language) follow
	// the site's languages, not admin.NewCtx's en.
	if len(k.locales.writable) > 0 {
		ctx.ContentLocales = k.locales.writable
		ctx.DefaultContentLocale = k.locales.def
	}

	return admin.NewS(ctx)
}

// translate looks the cms's strings up in the check's locale.
func (k publishGate) translate() translate {
	ctx := k.s().Ctx()

	return func(key string, pairs ...string) string { return tr(ctx, key, pairs...) }
}

// blocks are the findings on a page's blocks: a kind the site no
// longer has, a missing shared block, an active block without a required
// value, a page with nothing to show.
func (k publishGate) blocks(p *PageRow) []checkIssue {
	var out []checkIssue
	s := k.s()
	rows := blockRows(p.Content())
	active := 0
	for i, row := range rows {
		key := fmt.Sprintf("blocks.%d", i)
		kind := rowKind(row)
		fields, registered := k.c.apiBlockFields(s, kind)
		switch {
		case !registered:
			out = append(out, checkIssue{"error", key, fmt.Sprintf("Block kind [%s] is not registered: the site skips this block.", kind),
				draftProblem{Key: "block_kind", Pairs: []string{"kind", kind}}})

			continue
		case row["active"] == false:
			out = append(out, checkIssue{level: "warning", field: key, message: fmt.Sprintf("The %s block is off.", kind)})

			continue
		}
		active++
		if ref, shared := sharedRef(row); shared {
			if source, err := k.c.store.sharedBlock(k, ref); err != nil || source == nil || source.Kind != kind {
				out = append(out, checkIssue{"error", key, fmt.Sprintf("Shared block [%d] is gone: the site skips this block.", ref),
					draftProblem{Key: "shared_gone", Pairs: []string{"kind", kind}}})
			}

			continue
		}
		data := asMap(row["data"])
		for _, f := range fields {
			if !f.required {
				continue
			}
			for _, locale := range k.requiredLocales(f) {
				value := data[f.key]
				if f.translatable {
					value = asMap(value)[locale]
				}
				if k.blankValue(apiField{kind: f.kind}, value) {
					out = append(out, checkIssue{"error", key + ".data." + f.key + suffix(f.translatable, locale),
						fmt.Sprintf("The %s block has no %s%s.", kind, f.label, inLocale(f.translatable, locale)),
						draftProblem{Key: "block_field", Pairs: []string{"kind", kind, "field", f.label, "locale", locale}}})
				}
			}
		}
	}
	if active == 0 && noText(p.Translations("body")[k.locales.def]) {
		out = append(out, checkIssue{level: "warning", field: "blocks", message: "The page has no active block and no body: it shows only its heading."})
	}

	return out
}

// requiredLocales are the locales a required field must hold a value in:
// every shown one for a translatable field.
func (k publishGate) requiredLocales(f apiField) []string {
	if f.translatable && len(k.locales.active) > 0 {
		return k.locales.active
	}

	return []string{k.locales.def}
}

// names are the locales the site shows that p has no name in.
func (k publishGate) names(p *PageRow) []draftProblem {
	var out []draftProblem
	names := p.Translations(requiredText)
	for _, locale := range k.locales.active {
		if name, _ := names[locale].(string); strings.TrimSpace(name) == "" {
			out = append(out, draftProblem{"name", []string{"locale", locale}, "translations." + locale + "." + requiredText})
		}
	}

	return out
}

// draft is what keeps next, live with its draft over it, off the
// site: a missing name, a block that would not show whole, a place the tree
// no longer allows.
func (k publishGate) draft(live, next *PageRow) ([]draftProblem, error) {
	out := k.names(next)
	for _, issue := range k.blocks(next) {
		if issue.level == "error" {
			issue.problem.field = issue.field
			out = append(out, issue.problem)
		}
	}
	p := placement{
		id: next.ID, typ: next.Type, parentID: next.ParentID,
		typeChanged: next.Type != live.Type, parentChanged: !sameID(next.ParentID, live.ParentID),
	}
	if p.typeChanged || p.parentChanged {
		msg, err := k.c.checkPlacement(k, k.translate(), p)
		if err != nil {
			return nil, err
		}
		if msg != "" {
			out = append(out, draftProblem{"other", []string{"message", msg}, "parent_id"})
		}
	}

	return out, nil
}

// draftProblemsOf is publishGate.draft outside an API call.
func (c *CMS) draftProblemsOf(ctx context.Context, live, next *PageRow) ([]draftProblem, error) {
	k, err := c.publishGate(ctx)
	if err != nil {
		return nil, err
	}

	return k.draft(live, next)
}

// blankValue: a required field without a value (a translatable one without
// one in the default locale).
func (k publishGate) blankValue(f apiField, value any) bool {
	if locales, ok := value.(map[string]any); f.translatable && ok {
		value = locales[k.locales.def]
	}
	switch v := value.(type) {
	case nil:
		return true
	case string:
		return strings.TrimSpace(v) == ""
	case []any:
		return len(v) == 0
	}

	return false
}
