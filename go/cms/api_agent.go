package cms

import (
	"fmt"
	"slices"
	"strings"

	"github.com/DiVotek/tbtop/packages/go/admin"
	"go.laravel.com/db"
)

/* What an agent working on the site alone reads before and after a write:
GET describe (the site's locales, page types, block kinds and page counts in
one call), GET pages/{id}/check (what is wrong with a page, in the cms's
terms) and GET pages/{id}/markdown (the page as an agent reads it, a draft
too). */

// describe is GET /describe: what the site is made of, in one call.
func (a *apiCall) describe() (apiAnswer, error) {
	s := a.s()
	settings, err := a.c.frontendSettings(a)
	if err != nil {
		return apiAnswer{}, err
	}
	types := []any{}
	for _, key := range a.c.baseTypeOrder() {
		entry := a.c.pageTypes[key]
		allowed, requiresParent, maxDepth := a.c.nesting(key)
		subtypes := []any{}
		for _, sub := range a.c.subtypesOf(key) {
			subtypes = append(subtypes, Obj("key", sub.key, "label", hostText(s.Ctx(), sub.label()),
				"fields", briefFields(a.c.apiFieldsOf(s, sub.key), "fields.")))
		}
		item := Obj("key", key, "label", hostText(s.Ctx(), entry.label()),
			"allowed_children", orEmpty(allowed), "requires_parent", requiresParent, "max_depth", maxDepth,
			"source_backed", a.c.sourceTypeRefusal(a.translate(), key) != "",
			"fields", briefFields(a.c.apiFieldsOf(s, key), "fields."))
		if keys := a.c.schemaKeysOf(&PageRow{Type: key}); len(keys) > 0 {
			item.Set("schema_types", keys)
		}
		if len(subtypes) > 0 {
			// A subtype's fields come on top of the type's (one it declares
			// again replaces the type's); create with "subtype" or type set
			// to the subtype's key.
			item.Set("subtypes", subtypes)
		}
		types = append(types, item)
	}
	if refused := a.unknownKinds(); refused != nil {
		return *refused, nil
	}
	blockList := a.blockBriefs(s)
	specs, err := a.c.settingsSpecs(s, s.Ctx())
	if err != nil {
		return apiAnswer{}, err
	}
	collections, err := a.collectionBriefs()
	if err != nil {
		return apiAnswer{}, err
	}
	groups := make([]any, len(specs))
	for i, spec := range specs {
		groups[i] = Obj("key", spec.key, "label", spec.label)
	}
	counts, err := a.pageCounts()
	if err != nil {
		return apiAnswer{}, err
	}

	return apiJSON(200, Obj(
		"site", Obj("name", nullable(siteNameIn(settings, Locales{Locale: a.locales.def, Fallback: a.locales.def})), "url", a.c.absolute("/")),
		"locales", Obj("default", a.locales.def, "active", orEmpty(a.locales.active), "writable", orEmpty(a.locales.writable)),
		"page_fields", briefFields(commonAPIFields(a.translate()), ""),
		"page_types", types,
		"blocks", blockList,
		"schema_types", a.schemaBriefs(s),
		"pages", counts,
		"layouts", a.layoutBriefs(),
		"settings", groups,
		"collections", collections,
		"access", string(a.token.access),
		"notes", a.describeNotes(),
	)), nil
}

// pageCounts are the pages out of the trash by type and status.
func (a *apiCall) pageCounts() ([]any, error) {
	type count struct {
		Type   string `db:"type"`
		Status string `db:"status"`
		N      int64  `db:"n"`
	}
	rows, err := db.Table(tablePages).Select("type", "status").SelectRaw("count(*) as n").WhereNull("deleted_at").
		GroupBy("type", "status").OrderBy("type").OrderBy("status").Get[count](a)
	if err != nil {
		return nil, err
	}
	out := []any{}
	for _, r := range rows {
		out = append(out, Obj("type", r.Type, "status", r.Status, "count", r.N))
	}

	return out, nil
}

// checkIssue is one finding of a page check.
type checkIssue struct {
	level, field, message string
	// problem is an error on a block as the editor words it.
	problem draftProblem
}

// checkPage is GET /pages/{id}/check: what keeps the page from being whole
// in a locale the site shows: errors block a good publish, warnings are
// worth a look.
func (a *apiCall) checkPage() (apiAnswer, error) {
	t, refused, err := a.openRead()
	if refused != nil || err != nil {
		return deref(refused), err
	}
	p := t.page
	slugs, err := a.c.store.slugs(a, []int64{p.ID})
	if err != nil {
		return apiAnswer{}, err
	}
	var issues []checkIssue
	add := func(level, field, format string, args ...any) {
		issues = append(issues, checkIssue{level: level, field: field, message: fmt.Sprintf(format, args...)})
	}
	names := p.Translations("name")
	for _, locale := range a.locales.active {
		if noText(names[locale]) {
			add("error", "translations."+locale+".name", `No name in "%s", which the site shows.`, locale)
		}
		if !p.IsSystem && !hasSlug(slugs, locale) {
			add("error", "translations."+locale+".slug", `No address in "%s": the page is not reachable there.`, locale)
		}
	}
	for _, gap := range seoGaps(p, a.locales.active) {
		if gap.key == "title" {
			add("warning", "translations."+gap.locale+".seo.title", `No SEO title in "%s": the name is used.`, gap.locale)
		} else {
			add("warning", "translations."+gap.locale+".seo.description", `No SEO description in "%s".`, gap.locale)
		}
	}
	issues = append(issues, a.checkBlocks(p)...)
	if t.draft != nil && p != t.live {
		add("warning", "draft", "The page has edits that are not published yet: visitors see the version before them.")
	}
	if p.Status != "published" {
		add("warning", "status", "The page is a draft: visitors do not see it.")
	}
	list := []any{}
	errors := 0
	for _, i := range issues {
		if i.level == "error" {
			errors++
		}
		list = append(list, Obj("level", i.level, "field", i.field, "message", i.message))
	}

	return apiJSON(200, Obj("id", p.ID, "ok", errors == 0, "issues", list)), nil
}

// checkBlocks are the findings on a page's blocks: a kind the site no
// longer has, a missing shared block, an active block without a required
// value, a page with nothing to show.
func (a *apiCall) checkBlocks(p *PageRow) []checkIssue {
	var out []checkIssue
	s := a.s()
	rows := blockRows(p.Content())
	active := 0
	for i, row := range rows {
		key := fmt.Sprintf("blocks.%d", i)
		kind := rowKind(row)
		fields, registered := a.c.apiBlockFields(s, kind)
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
			if source, err := a.c.store.sharedBlock(a, ref); err != nil || source == nil || source.Kind != kind {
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
			for _, locale := range a.requiredLocales(f) {
				value := data[f.key]
				if f.translatable {
					value = asMap(value)[locale]
				}
				if a.blankValue(apiField{kind: f.kind}, value) {
					out = append(out, checkIssue{"error", key + ".data." + f.key + suffix(f.translatable, locale),
						fmt.Sprintf("The %s block has no %s%s.", kind, f.label, inLocale(f.translatable, locale)),
						draftProblem{Key: "block_field", Pairs: []string{"kind", kind, "field", f.label, "locale", locale}}})
				}
			}
		}
	}
	if active == 0 && noText(p.Translations("body")[a.locales.def]) {
		out = append(out, checkIssue{level: "warning", field: "blocks", message: "The page has no active block and no body: it shows only its heading."})
	}

	return out
}

// requiredLocales are the locales a required field must hold a value in:
// every shown one for a translatable field.
func (a *apiCall) requiredLocales(f apiField) []string {
	if f.translatable && len(a.locales.active) > 0 {
		return a.locales.active
	}

	return []string{a.locales.def}
}

func suffix(translatable bool, locale string) string {
	if translatable {
		return "." + locale
	}

	return ""
}

func inLocale(translatable bool, locale string) string {
	if translatable {
		return fmt.Sprintf(` in "%s"`, locale)
	}

	return ""
}

// noText is no value or only spaces.
func noText(v any) bool {
	s, ok := v.(string)

	return v == nil || (ok && strings.TrimSpace(s) == "")
}

func hasSlug(slugs []SlugRow, locale string) bool {
	for _, s := range slugs {
		if s.Locale == locale {
			return true
		}
	}

	return false
}

// pageMarkdown is GET /pages/{id}/markdown?locale=: the page as its
// markdown twin shows it, a draft too, whether or not the site serves
// markdown to visitors.
func (a *apiCall) pageMarkdown() (apiAnswer, error) {
	t, refused, err := a.openRead()
	if refused != nil || err != nil {
		return deref(refused), err
	}
	p := t.page
	locale := a.locales.def
	if v, ok := a.input["locale"].(string); ok && v != "" {
		locale = v
	}
	languages, err := a.c.store.languages(a)
	if err != nil {
		return apiAnswer{}, err
	}
	if !containsLocale(languages, locale) {
		var errs apiErrors
		errs.add("locale", msgInvalid("locale"))

		return apiInvalid(&errs), nil
	}
	settings, err := a.c.frontendSettings(a)
	if err != nil {
		return apiAnswer{}, err
	}
	rc := a.c.newResolveContext(a, Locales{Locale: locale, Fallback: a.locales.def, All: localeList(languages)}, now(a))
	source, ok, err := a.c.pageSource(rc, p)
	if err != nil {
		return apiAnswer{}, err
	}
	if !ok {
		return apiMessage(409, "The page's source object is gone: the site shows nothing."), nil
	}
	rc.source = source
	answer, err := a.c.markdownAnswer(rc, p, languages, newDiscovery(settings), settings, false)
	if err != nil {
		return apiAnswer{}, err
	}

	return apiJSON(200, Obj("id", p.ID, "locale", locale, "status", p.Status, "markdown", answer.body)), nil
}

func containsLocale(languages []LanguageRow, locale string) bool {
	for _, l := range languages {
		if l.Locale == locale {
			return true
		}
	}

	return false
}

// askedKinds are the block kinds describe's blocks names (a list, a comma
// list or "all").
func (a *apiCall) askedKinds() map[string]bool {
	asked := map[string]bool{}
	switch v := a.input["blocks"].(type) {
	case string:
		for _, k := range strings.Split(v, ",") {
			if k = strings.TrimSpace(k); k != "" {
				asked[k] = true
			}
		}
	case []any:
		for _, k := range v {
			if text, ok := k.(string); ok {
				asked[text] = true
			}
		}
	}

	return asked
}

// unknownKinds refuses a describe whose blocks names a kind the site lacks
// ("hero" for Hero), naming the kinds it has: left out, the kind would come
// back without its fields and nothing would say why.
func (a *apiCall) unknownKinds() *apiAnswer {
	var unknown []string
	for kind := range a.askedKinds() {
		if _, ok := a.c.blocks[kind]; !ok && kind != "all" {
			unknown = append(unknown, kind)
		}
	}
	if len(unknown) == 0 {
		return nil
	}
	slices.Sort(unknown)
	var errs apiErrors
	errs.add("blocks", fmt.Sprintf("No block kind %s; the kinds are (case matters): %s.", strings.Join(unknown, ", "), strings.Join(a.c.blockOrder, ", ")))

	return ptr(apiInvalid(&errs))
}

// blockBriefs are the block kinds, with their fields for the kinds the call
// asks for (blocks: a list, a comma list or "all").
func (a *apiCall) blockBriefs(s *admin.S) []any {
	asked := a.askedKinds()
	out := []any{}
	for _, kind := range a.c.blockOrder {
		entry := a.c.blocks[kind]
		if len(asked) > 0 && !asked["all"] && !asked[entry.kind] {
			continue // asked for some kinds: only those
		}
		item := Obj("kind", entry.kind, "label", hostText(s.Ctx(), entry.label()))
		if d, ok := entry.block.(Described); ok {
			item.Set("description", hostText(s.Ctx(), d.Description()))
		}
		if asked["all"] || asked[entry.kind] {
			fields, _ := a.c.apiBlockFields(s, entry.kind)
			item.Set("fields", briefFields(fields, ""))
		}
		out = append(out, item)
	}

	return out
}

// schemaBriefs are the site's schema types, sorted, with the fields of those
// that have their own.
func (a *apiCall) schemaBriefs(s *admin.S) []any {
	out := []any{}
	for _, key := range sortedKeys(a.c.schemaTypes) {
		item := Obj("key", key, "label", a.c.schemaLabel(func(k string) (string, bool) {
			label := tr(s.Ctx(), k)

			return label, label != k
		}, key))
		if fields := a.c.apiSchemaFields(s, key); len(fields) > 0 {
			item.Set("fields", briefFields(fields, "schema.fields."))
		}
		out = append(out, item)
	}

	return out
}

// describeNotes are describe's hints: in the operations' terms for an
// operation call (cms.pages.setBlocks), in the routes' for the REST API.
func (a *apiCall) describeNotes() []any {
	common := []any{
		"Fields read `key (label): kind, flags`. A page has page_fields plus its type's fields (under fields.*).",
		"A media value takes an id or {url, alt}: the file is imported into the library.",
		"A page publishes one of its type's schema_types in its JSON-LD (the first unless it picked another). Pick one and fill the type's fields with \"schema\": {\"type\", \"fields\"} on a page write; the page answer shows them.",
	}
	if a.c.cfg.Drafts {
		common = append(common, "A write of a published page goes to its draft and the site keeps the published version: the answer has draft: true. Publishing the page puts the draft on the site; \"publish\": true on a write does both at once. A read answers with the draft over the page; live=1 reads what the site shows.")
	}
	if a.params != nil {
		return append(common,
			"Blocks list kind and label; cms.site.describe({blocks: [\"Hero\"]}) (a kind exactly as listed, or \"all\") adds their fields.",
			"A page's blocks are written whole with cms.pages.setBlocks: read the page with cms.pages.get, change its blocks and send them back with its lock_version. A repeater's rows are written whole too: send every row with every locale.",
			"Settings: cms.settings.list, then cms.settings.get({key}) and cms.settings.set({key, values}) (only the keys sent change). The identity group is who runs the site (type, legal name, address, opening hours) behind its JSON-LD.",
			"Collections (phones, emails, social links, the site's lists): cms.entries.list({collection}), cms.entries.save({collection, id?, data}), cms.entries.delete({collection, id}) to the trash, cms.entries.restore({collection, id}) back.",
			"Layouts: cms.layouts.get({key}), own values with cms.layouts.update({key, values}), an area's blocks with cms.layouts.setBlocks({key, area, blocks}). Shared blocks: cms.sharedBlocks.list, get, save and delete.",
			"Redirects: cms.redirects.list, cms.redirects.save, cms.redirects.delete (only one this token made). A draft goes to the trash with cms.pages.trash and comes back with cms.pages.restore.",
			"Form submissions (visitors' personal data): cms.submissions.list({form}) and cms.submissions.delete({id}), only with a token issued with --submissions.",
			"A category's page answer has starter_blocks: by child type, the blocks ({id, kind}, empty) a new child page starts with; they are set in the admin. Fill them, or swap one for a shared block with {\"shared\": id}, through cms.pages.setBlocks.",
			"Lists take where, sort, fields, limit and offset and answer {items, more}: describe(\"cms.pages\") names the fields each list filters on.",
		)
	}

	return append(common,
		"Blocks list kind and label; describe with blocks: [\"Hero\"] (a kind exactly as listed, or \"all\") adds their fields.",
		"A page's blocks are written whole with PUT pages/{id}/blocks; read the page first and send its ETag as If-Match. A repeater's rows are written whole too: send every row with every locale.",
		"Settings groups: read one with GET settings/{key}, change only the keys sent with PATCH settings/{key}. The identity group is who runs the site (type, legal name, address, opening hours) behind its JSON-LD.",
		"Redirects: GET redirects, POST redirects, DELETE redirects/{id} (only one this token made).",
		"Collections (phones, emails, social links, the site's lists): GET collections/{key}/entries; POST, PATCH or DELETE an entry (to the trash; POST …/{id}/restore brings it back).",
		"Layouts: GET layouts/{key}; own values with PATCH layouts/{key}, an area's blocks with PUT layouts/{key}/areas/{area}. Shared blocks: GET/POST shared-blocks, PATCH/DELETE shared-blocks/{id}.",
		"A draft goes to the trash with DELETE pages/{id} and comes back with POST pages/{id}/restore.",
		"Form submissions (visitors' personal data): GET forms/{form}/submissions, DELETE submissions/{id}, only with a token issued with --submissions.",
		"A category's page answer has starter_blocks: by child type, the blocks ({id, kind}, empty) a new child page starts with; they are set in the admin. Fill them, or swap one for a shared block with {\"shared\": id}, through PUT pages/{id}/blocks.",
	)
}

// seoGap is an SEO text a page lacks in a locale the site shows.
type seoGap struct{ locale, key string }

// seoGaps are the SEO title and description p lacks in locales, the
// warnings cms.pages.check gives and the seo_missing of a page brief.
func seoGaps(p *PageRow, locales []string) []seoGap {
	seo := p.Seo()
	var out []seoGap
	for _, locale := range locales {
		for _, key := range []string{"title", "description"} {
			if noText(asMap(seo[key])[locale]) {
				out = append(out, seoGap{locale, key})
			}
		}
	}

	return out
}
