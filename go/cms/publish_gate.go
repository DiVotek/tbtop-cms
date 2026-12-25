package cms

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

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
func (g publishGate) s() *admin.S {
	ctx := admin.NewCtx(g)
	ctx.Locale = g.locale
	// A form's translatable rules (required in the default language) follow
	// the site's languages, not admin.NewCtx's en.
	if len(g.locales.writable) > 0 {
		ctx.ContentLocales = g.locales.writable
		ctx.DefaultContentLocale = g.locales.def
	}

	return admin.NewS(ctx)
}

// translate looks the cms's strings up in the check's locale.
func (g publishGate) translate() translate {
	ctx := g.s().Ctx()

	return func(key string, pairs ...string) string { return tr(ctx, key, pairs...) }
}

// blocks are the findings on a page's blocks: a kind the site no
// longer has, a missing shared block, an active block without a required
// value, a page with nothing to show.
func (g publishGate) blocks(p *PageRow) []checkIssue {
	var out []checkIssue
	s := g.s()
	rows := blockRows(p.Content())
	active := 0
	for i, row := range rows {
		key := fmt.Sprintf("blocks.%d", i)
		kind := rowKind(row)
		fields, registered := g.c.apiBlockFields(s, kind)
		switch {
		case !registered:
			out = append(out, checkIssue{"error", key, fmt.Sprintf("Block kind [%s] is not registered: the site skips this block.", kind),
				draftProblem{Key: "block_kind", Pairs: []string{"kind", kind}, where: rowID(row)}})

			continue
		case row["active"] == false:
			out = append(out, checkIssue{level: "warning", field: key, message: fmt.Sprintf("The %s block is off.", kind)})

			continue
		}
		active++
		if ref, shared := sharedRef(row); shared {
			if source, err := g.c.store.sharedBlock(g, ref); err != nil || source == nil || source.Kind != kind {
				out = append(out, checkIssue{"error", key, fmt.Sprintf("Shared block [%d] is gone: the site skips this block.", ref),
					draftProblem{Key: "shared_gone", Pairs: []string{"kind", kind}, where: rowID(row)}})
			}

			continue
		}
		data := asMap(row["data"])
		for _, f := range fields {
			if !f.required {
				continue
			}
			for _, locale := range g.requiredLocales(f) {
				value := data[f.key]
				if f.translatable {
					value = asMap(value)[locale]
				}
				if g.blankValue(apiField{kind: f.kind}, value) {
					out = append(out, checkIssue{"error", key + ".data." + f.key + suffix(f.translatable, locale),
						fmt.Sprintf("The %s block has no %s%s.", kind, f.label, inLocale(f.translatable, locale)),
						draftProblem{Key: "block_field", Pairs: []string{"kind", kind, "field", f.label, "locale", locale},
							where: blockKey(rowID(row), f.key) + "." + locale}})
				}
			}
		}
	}
	if active == 0 && noText(p.Translations("body")[g.locales.def]) {
		out = append(out, checkIssue{level: "warning", field: "blocks", message: "The page has no active block and no body: it shows only its heading."})
	}

	return out
}

// requiredLocales are the locales a required field must hold a value in:
// every shown one for a translatable field.
func (g publishGate) requiredLocales(f apiField) []string {
	if f.translatable && len(g.locales.active) > 0 {
		return g.locales.active
	}

	return []string{g.locales.def}
}

// goingLive is a draft on its way to the site: next is live with draft over it,
// at when it shows.
type goingLive struct {
	draft      *pageDraft
	live, next *PageRow
	at         time.Time
}

// problems are what keeps d off the site: a missing name, a block that would
// not show whole, a value the editor's form refuses, a place the tree no
// longer allows, a page off the site by then, a change made on the page itself
// that the draft would write over. A gap the live page has already does not
// count: the draft leaves it as it was.
func (g publishGate) problems(d goingLive) ([]draftProblem, error) {
	out, err := g.gaps(d.next)
	if err != nil {
		return nil, err
	}
	if d.live.Status == "published" && len(out) > 0 {
		had, err := g.gaps(d.live)
		if err != nil {
			return nil, err
		}
		out = slices.DeleteFunc(out, func(p draftProblem) bool {
			return slices.ContainsFunc(had, func(q draftProblem) bool {
				return p.where == q.where && p.Key == q.Key && slices.Equal(p.Pairs, q.Pairs)
			})
		})
	}
	p := placement{
		id: d.next.ID, typ: d.next.Type, parentID: d.next.ParentID,
		typeChanged: d.next.Type != d.live.Type, parentChanged: !sameID(d.next.ParentID, d.live.ParentID),
	}
	if p.typeChanged || p.parentChanged {
		msg, err := g.c.checkPlacement(g, g.translate(), p)
		if err != nil {
			return nil, err
		}
		if msg != "" {
			out = append(out, draftProblem{Key: "other", Pairs: []string{"message", msg}, field: "parent_id"})
		}
	}
	if until := d.next.UnpublishAt; until != nil && !until.After(d.at) {
		out = append(out, draftProblem{Key: "expired", field: "unpublish_at"})
	}
	moved, err := d.draft.movedUnder(d.live)
	if moved {
		out = append(out, draftProblem{Key: "moved_under", field: "draft"})
	}

	return out, err
}

// gaps are what p lacks or holds wrong, whatever is on the site.
func (g publishGate) gaps(p *PageRow) ([]draftProblem, error) {
	out := g.names(p)
	for _, issue := range g.blocks(p) {
		if issue.level == "error" {
			issue.problem.field = issue.field
			out = append(out, issue.problem)
		}
	}
	refused, err := g.form(p)

	return append(out, refused...), err
}

// names are the locales the site shows that p has no name in.
func (g publishGate) names(p *PageRow) []draftProblem {
	var out []draftProblem
	names := p.Translations(requiredText)
	for _, locale := range g.locales.active {
		if name, _ := names[locale].(string); strings.TrimSpace(name) == "" {
			field := "translations." + locale + "." + requiredText
			out = append(out, draftProblem{Key: "name", Pairs: []string{"locale", locale}, field: field, where: field})
		}
	}

	return out
}

// form is what the rules of the editor's form refuse in p: its type's fields,
// its schema type's and its active blocks'. Publish in the editor runs them on
// submit; a draft is saved without them.
func (g publishGate) form(p *PageRow) ([]draftProblem, error) {
	s := g.s()
	ctx := s.Ctx()
	ec, err := g.c.editorContext(ctx)
	if err != nil {
		return nil, err
	}
	record := g.c.pageRecord(p, nil, nil)
	// input is where the API takes a field the form names so.
	input := map[string]string{}
	nodes := g.c.typeFieldNodes(s, ctx, p, ec)
	for _, sec := range g.c.typeSections(p) {
		for _, name := range fieldNamesOf(sec.entry.pageType.Fields(admin.NewS(nil))) {
			key := typeInputName(sec.subtype, name)
			if sec.subtype != "" && sec.subtype != p.subtype() {
				// The form hides it and sends nothing.
				delete(record, key)

				continue
			}
			input[key] = "fields." + name
			if sec.subtype != "" {
				delete(record, typeInputName("", name))
			}
		}
	}
	if f, ok := g.c.schemaFieldsOf(g.c.pageSchema(p).Key()); ok {
		seoKey := f.SeoKey()
		nodes = append(nodes, g.c.renamedForm(f.Fields(s), func(name string) string {
			key := schemaInputName(seoKey, name)
			input[key] = "schema.fields." + name

			return key
		}, ec)...)
	}
	where := map[string]string{}
	for i, row := range blockRows(p.Content()) {
		entry, registered := g.c.blocks[rowKind(row)]
		if _, shared := sharedRef(row); !registered || shared || row["active"] == false {
			continue
		}
		id := rowID(row)
		fields := g.c.renamedForm(entry.fields(s), func(name string) string {
			key := blockKey(id, name)
			input[key], where[key] = fmt.Sprintf("blocks.%d.data.%s", i, name), key

			return key
		}, ec)
		for _, f := range formFields(fields) {
			// blocks asks for the block's own values, in every shown locale.
			admin.ReplaceRules(f, func(rules []string) []string {
				return slices.DeleteFunc(rules, func(r string) bool { return r == "required" })
			})
		}
		nodes = append(nodes, fields...)
	}
	failed, err := g.c.formErrors(ctx, nodeList(nodes), record)
	if err != nil {
		return nil, err
	}
	var out []draftProblem
	for _, key := range sortedKeys(failed) {
		name, rest, _ := strings.Cut(key, ".")
		field, at := input[name], where[name]
		if at == "" {
			at = field
		}
		if rest != "" {
			field, at = field+"."+rest, at+"."+rest
		}
		// "Must be a URL" of an empty field and of a wrong value read the
		// same: only the value tells the old gap from a new one.
		value := record[name]
		if byKey, ok := value.(map[string]any); ok && rest != "" {
			value = byKey[rest]
		}
		if !g.blankValue(apiField{}, value) {
			at += fmt.Sprintf("=%v", value)
		}
		for _, message := range failed[key] {
			out = append(out, draftProblem{Key: "other", Pairs: []string{"message", message}, field: field, where: at})
		}
	}

	return out, nil
}

// draftProblems is publishGate.problems outside an API call, in locale's words.
func (c *CMS) draftProblems(ctx context.Context, locale string, d goingLive) ([]draftProblem, error) {
	g, err := c.publishGate(ctx)
	if err != nil {
		return nil, err
	}
	g.locale = locale

	return g.problems(d)
}

// blankValue: a required field without a value (a translatable one without
// one in the default locale).
func (g publishGate) blankValue(f apiField, value any) bool {
	if locales, ok := value.(map[string]any); f.translatable && ok {
		value = locales[g.locales.def]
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
