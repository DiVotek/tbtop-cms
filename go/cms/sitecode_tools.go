package cms

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/url"
	"slices"
	"strings"

	"go.laravel.com/db"
	"go.laravel.com/urls"
)

const siteFilesGuide = `The site's front is TSX files in the cms; you edit them with cms.files.read, cms.files.write and cms.files.publish.
- layout/Shell.tsx: header and footer around every page with code; gets children.
- templates/{type}.tsx: around every page of a type (article, page); gets { record, children }. record is the page's row: id, name, title, heading, summary, body (HTML), image, url, published_at, fields. children is the page's own code; null without any: show record.body then.
- pages/{id}.tsx: the code of one page, or pages/{id}.{locale}.tsx for one language. Create the page first (cms.pages.create): its slug, status, name and SEO live in its row, not in code.
- components/*.tsx, ui/*.tsx: anything you import, as import Faq from "@site/components/Faq".
- theme.css: the site's Tailwind v4 entry (@import, @theme).
Each file default-exports a React component. Besides site files it may import react, @tbtop/site, @site/data, @site/actions and the host's modules (d.ts under modules).
- Server data: export const data = ({ locale, record }) => ({ posts: latestPosts({ limit: 3 }) }) in a page, a template or the Shell; Go runs the functions before the render and the component gets the object as props. Only those three have data: pass it on to components as props. data sees no answers: pages(), site() and the other calls are placeholders the cms fills in after data returns, so return them whole (site: site(), not site().phones[0]) and read inside them in the component. data sees no other site file either.
- From @tbtop/site: t({ uk: "…", en: "…" }) picks the language, link(17) is a page's URL, media(42) a file's. Ids must be literals. Call them inside a component, never at the top level of a file.
- Forms: forms/booking.tsx exports the fields: export const fields: FormField[] = [{ name: "guests", label: { uk: "Гості", en: "Guests" }, type: "number", required: true, min: 1, max: 12 }, …] (import type { FormField } from "@tbtop/site") with type one of text, email, tel, textarea, date (YYYY-MM-DD), time (HH:MM), number, select (options: ["a", "b"] or [{ value, label }]), checkbox. Draw the form yourself (import { fields } from "@site/forms/booking" for the labels) and send it with await submitForm("booking", values) from @site/actions: { ok: true }, or { ok: false, errors } by field name in the page's language. The cms checks the values, keeps the submission in the inbox with notifications (name, email and phone fields name the lead), and in a draft preview only checks.
- Site data from the admin: pages({ type, parent, limit }) cards (name, url, summary, image, published_at, fields), site() for the name, logo, phones, emails, socials, address and opening hours, entries({ collection }) for a collection. Read them in data instead of writing contacts or lists into code; record.alternates is the page in the other languages.
- Links between the site's pages are <Link href={link(17)}> from @tbtop/site, not <a>: the next page loads without a reload and layout/Shell.tsx stays mounted (an open menu, a player keep their state; close a menu on navigation yourself). Use <a> for other sites, files, tel: and mailto:.
- Interactive parts (dialog, select, menu, tabs, accordion, tooltip, date picker) come from @ui-sdk/react: import { Dialog, DialogTrigger, DialogContent } from "@ui-sdk/react/dialog". It has no styles: wrap it in a ui/*.tsx file with the site's classes and use that. A DialogContent has no place of its own: "fixed inset-0 m-auto h-fit w-full max-w-md" centers it. Read cms.files.uiDocs first; do not write focus or keyboard handling by hand.
- Type a component's props: function Button({ children, variant = "primary" }: { children: ReactNode; variant?: "primary" | "ghost" }). A save refuses new type errors: a misspelled or missing prop, a wrong value, wherever the component is used. cms.files.read with types: true shows the props of the components you name; import type { SiteRecord } from "@tbtop/site" is a template's record.
- The page's text for agents (its .md) is made from its HTML without the Shell. A component file may say it better, from the same props: export const markdown = ({ items }: Props) => items.map((i) => "### " + i.q + "\n\n" + i.a).join("\n\n"), JSX instead of a string, or export const markdown = false to leave the component out. Write it only where the HTML is not enough (tabs, charts, a calculator) or is of no use to a reader (decoration, sharing, related links).
- export const schema = ({ items }: Props) => ({ "@type": "FAQPage", mainEntity: […] }) adds schema.org markup from the component's props. Neither reaches the browser.
- Write whole Tailwind class names.
cms.files.write saves drafts of several files at once, or none of them: it compiles them and renders the pages they change, and answers the errors, or the preview links and what changed in the text and the schema.org markup of the first pages (without the Shell; a change of looks shows only in the preview). For a small change send edits, not the whole source. Others may have drafts too: cms.files.publish publishes only the paths you name.`

const siteCheckedPages = 20

// siteDiffedPages are the pages whose text a save compares with the one before.
const siteDiffedPages = 3

func siteFileTools() []mcpTool {
	return []mcpTool{
		{path: "cms.files.list", run: (*apiCall).siteList, returns: returns[siteFileList],
			description: "The site's front files (drafts): path, lock_version, state against the published release (same, changed, new), the page a pages/ file belongs to; deleted lists published files a draft removes."},
		{path: "cms.files.read", run: (*apiCall).siteRead, required: []string{"paths"}, returns: returns[siteFileSources],
			properties: map[string]any{"paths": toolPaths(""),
				"types": map[string]any{"type": "boolean", "description": "Instead of the sources, only the declarations: the props each component, template or layout takes. Enough to use a component you do not change."}},
			description: "Draft sources of the site's front files, with lock_version."},
		{path: "cms.files.write", writes: true, run: (*apiCall).siteWrite, required: []string{"files"}, returns: returns[siteSaved],
			properties: map[string]any{"files": map[string]any{"type": "array", "items": map[string]any{"type": "object", "properties": map[string]any{
				"path": toolStr("layout/Shell.tsx, components/Faq.tsx, pages/17.tsx, theme.css"), "source": map[string]any{"type": []any{"string", "null"}, "description": "The whole file; null deletes it."},
				"edits": map[string]any{"type": "array", "description": "Instead of source, for a file that exists: replacements made in order. old is copied exactly and is in the file once.",
					"items": map[string]any{"type": "object", "properties": map[string]any{"old": toolStr(""), "new": toolStr("")}, "required": []string{"old", "new"}}},
				"lock_version": toolInt("The one you read; leave out for a new file.")}, "required": []string{"path"}}}},
			description: "Save drafts of one or several files.\n\n" + siteFilesGuide},
		{path: "cms.files.uiDocs", run: (*apiCall).uiDocs,
			properties: map[string]any{"page": toolStr("dialog, select, menu … or a guide: styling-and-animation, parts-and-composition, forms. Leave out for the list."),
				"section": toolStr("A heading of the page, for the sections the answer lists under more.")},
			description: "Docs of @ui-sdk/react, the library of behaviours (focus, keyboard, ARIA) site files import for a dialog, select, menu, tabs, calendar and the like. Read a component's page before you use it."},
		{path: "cms.files.preview", run: (*apiCall).sitePreviewLinks, required: []string{"pages"}, returns: returns[sitePreviews],
			properties:  map[string]any{"pages": map[string]any{"type": "array", "items": map[string]any{"type": "integer"}, "description": "Page ids, up to 50."}},
			description: "Signed draft links of the pages you name: each shows every file draft, as cms.files.write's previews do. A page's own preview_url (cms.pages.get) shows its unpublished row, not the file drafts."},
		{path: "cms.files.publish", writes: true, run: (*apiCall).sitePublish, required: []string{"paths"}, returns: returns[sitePublished],
			properties:  map[string]any{"paths": toolPaths("The drafts to publish, a deleted file too."), "note": toolStr("What changed, for the release list.")},
			description: "Publish the drafts you name as one release; the others stay drafts (drafts_left). Refused when what you name does not work without another draft."},
		{path: "cms.files.releases", run: (*apiCall).siteReleases, returns: returns[siteReleaseList], description: "The last 20 releases of the site's front files."},
		{path: "cms.files.rollback", writes: true, run: (*apiCall).siteRollback, required: []string{"release"}, returns: returns[siteRolledBack],
			properties:  map[string]any{"release": toolInt("A release id."), "discard_drafts": map[string]any{"type": "boolean", "description": "Drop the unpublished drafts."}},
			description: "Put every file back as a release had it, as a new release. Page rows (texts, slugs, SEO) stay as they are."},
	}
}

// sameVersion: the lock_version an agent sent, as JSON or a script's number
// gives it, is the row's.
func sameVersion(sent any, version int64) bool {
	n, ok := asInteger(sent)

	return ok && n == version
}

func toolPaths(description string) map[string]any {
	out := map[string]any{"type": "array", "items": map[string]any{"type": "string"}}
	if description != "" {
		out["description"] = description
	}

	return out
}

func blobHash(source string) string {
	sum := sha256.Sum256([]byte(source))

	return hex.EncodeToString(sum[:])
}

// siteDiff is the drafts against the published files.
func siteDiff(drafts, published map[string]string) (changed, added, deleted []string) {
	for _, p := range slices.Sorted(maps.Keys(drafts)) {
		if old, ok := published[p]; !ok {
			added = append(added, p)
		} else if old != drafts[p] {
			changed = append(changed, p)
		}
	}
	for _, p := range slices.Sorted(maps.Keys(published)) {
		if _, ok := drafts[p]; !ok {
			deleted = append(deleted, p)
		}
	}

	return changed, added, deleted
}

// siteTree is the drafts and the published files.
func (a *apiCall) siteTree(ctx context.Context) (rows map[string]SiteFileRow, published map[string]string, err error) {
	if rows, err = siteDrafts(ctx); err != nil {
		return nil, nil, err
	}
	v, err := a.c.publishedSite(ctx)
	if err != nil || v == nil {
		return rows, map[string]string{}, err
	}

	return rows, v.files, nil
}

func (a *apiCall) siteList() (apiAnswer, error) {
	rows, published, err := a.siteTree(a)
	if err != nil {
		return apiAnswer{}, err
	}
	changed, added, deleted := siteDiff(draftSources(rows), published)
	out := make([]any, 0, len(rows))
	for _, p := range slices.Sorted(maps.Keys(rows)) {
		state := "same"
		if slices.Contains(changed, p) {
			state = "changed"
		} else if slices.Contains(added, p) {
			state = "new"
		}
		item := map[string]any{"path": p, "lock_version": rows[p].LockVersion, "state": state}
		var id int64
		if _, err := fmt.Sscanf(p, "pages/%d.", &id); err == nil {
			if page, err := a.c.store.page(a, id); err == nil && page != nil {
				name, _ := pageText(page, "name", Locales{Locale: a.locales.def, Fallback: a.locales.def})
				item["page"] = name
			}
		}
		out = append(out, item)
	}

	return apiJSON(200, map[string]any{"data": out, "deleted": orEmpty(deleted)}), nil
}

func (a *apiCall) siteRead() (apiAnswer, error) {
	rows, err := siteDrafts(a)
	if err != nil {
		return apiAnswer{}, err
	}
	var signatures map[string]string
	isTypes := a.input["types"] == true
	if isTypes {
		if signatures = a.siteSignatures(draftSources(rows)); signatures == nil {
			return siteRefused(422, "This site does not check types: read the sources."), nil
		}
	}
	out, missing := []any{}, []string{}
	for _, path := range a.inputPaths() {
		row, ok := rows[path]
		switch {
		case !ok:
			missing = append(missing, path)
		case isTypes:
			out = append(out, map[string]any{"path": path, "types": signatures[path]})
		default:
			out = append(out, map[string]any{"path": path, "source": row.Source, "lock_version": row.LockVersion})
		}
	}

	return apiJSON(200, map[string]any{"data": out, "missing": missing}), nil
}

func (a *apiCall) inputPaths() []string {
	var out []string
	list, _ := a.input["paths"].([]any)
	for _, p := range list {
		if path, ok := p.(string); ok && !slices.Contains(out, path) {
			out = append(out, path)
		}
	}

	return out
}

type siteChange struct {
	path, source string
	isDelete     bool
}

func (a *apiCall) siteChanges(rows map[string]SiteFileRow) ([]siteChange, []string) {
	list, _ := a.input["files"].([]any)
	var changes []siteChange
	var errs []string
	for _, item := range list {
		f, _ := item.(map[string]any)
		path, _ := f["path"].(string)
		raw, hasSource := f["source"]
		source, isText := raw.(string)
		edits, hasEdits := f["edits"].([]any)
		switch row, exists := rows[path]; {
		case !sitePath.MatchString(path):
			errs = append(errs, fmt.Sprintf("%q: a path is theme.css or layout|components|ui|templates|pages/Name.tsx", path))
		case slices.ContainsFunc(changes, func(c siteChange) bool { return c.path == path }):
			errs = append(errs, path+": listed twice")
		case hasSource == hasEdits:
			errs = append(errs, path+": send source (null deletes the file) or edits, one of them")
		case !hasEdits && !isText && raw != nil:
			errs = append(errs, path+": source is text, or null to delete")
		case !exists && !isText:
			errs = append(errs, path+": no such file")
		case exists && !sameVersion(f["lock_version"], row.LockVersion):
			errs = append(errs, path+": lock_version is missing or stale, read the file first")
		case hasEdits:
			edited, bad := siteEdits(path, row.Source, edits)
			errs = append(errs, bad...)
			changes = append(changes, siteChange{path: path, source: edited})
		default:
			changes = append(changes, siteChange{path: path, source: source, isDelete: !isText})
		}
	}
	if len(list) == 0 {
		errs = append(errs, "files is empty")
	}

	return changes, errs
}

func (a *apiCall) siteWrite() (apiAnswer, error) {
	rows, published, err := a.siteTree(a)
	if err != nil {
		return apiAnswer{}, err
	}
	changes, errs := a.siteChanges(rows)
	if len(errs) > 0 {
		return siteRefused(422, "Nothing was saved.", errs...), nil
	}
	files := draftSources(rows)
	before := maps.Clone(files)
	paths := map[string]bool{}
	for _, ch := range changes {
		paths[ch.path] = true
		if ch.isDelete {
			delete(files, ch.path)
		} else {
			files[ch.path] = ch.source
		}
	}
	check, errs, err := a.siteCheck(newSiteView(files), newSiteView(before), paths)
	if err != nil {
		return apiAnswer{}, err
	}
	if len(errs) > 0 {
		return siteRefused(422, "The files do not compile or render; nothing was saved.", errs...), nil
	}
	stale := errors.New("stale")
	err = db.Transaction(a, func(ctx context.Context) error {
		for _, ch := range changes {
			row, exists := rows[ch.path]
			q := db.Table(tableSiteFiles).WhereEq("id", row.ID).WhereEq("lock_version", row.LockVersion)
			var n int64 = 1
			var err error
			switch {
			case ch.isDelete:
				n, err = q.Delete(ctx)
			case exists:
				n, err = q.Update(ctx, db.Values{"source": ch.source, "lock_version": row.LockVersion + 1, "updated_at": now(ctx)})
			default:
				_, err = db.Table(tableSiteFiles).InsertGetID(ctx, db.Values{"path": ch.path, "source": ch.source, "lock_version": 0, "updated_at": now(ctx)})
			}
			if err != nil {
				return err
			}
			if n == 0 {
				return stale
			}
		}

		return nil
	})
	if errors.Is(err, stale) {
		return siteRefused(409, "A file changed since you read it; nothing was saved."), nil
	}
	if err != nil {
		return apiAnswer{}, err
	}
	saved := []any{}
	for _, ch := range changes {
		if row, exists := rows[ch.path]; exists && !ch.isDelete {
			saved = append(saved, map[string]any{"path": ch.path, "lock_version": row.LockVersion + 1})
		} else if !ch.isDelete {
			saved = append(saved, map[string]any{"path": ch.path, "lock_version": 0})
		}
	}
	check["saved"] = saved
	changed, added, deleted := siteDiff(files, published)
	check["other_drafts"] = orEmpty(slices.DeleteFunc(slices.Concat(changed, added, deleted), func(p string) bool { return paths[p] }))
	check["next"] = "Look at the previews (they show every draft, other_drafts too; cms.files.preview gives other pages'), then cms.files.publish with your paths."

	return apiJSON(200, check), nil
}

// uses reports whether the page's files in v reach one of paths.
func (a *apiCall) siteUses(v *siteView, page *PageRow, locale string, paths map[string]bool) bool {
	f, ok := v.pageFiles(page, locale)

	return ok && a.siteFilesUse(v, f, paths)
}

func (a *apiCall) siteFilesUse(v *siteView, f pageFiles, paths map[string]bool) bool {
	for _, p := range f.list() {
		if paths[p] {
			return true
		}
		linked, err := a.c.linkFile(v, p)
		if err != nil {
			return true
		}
		if slices.ContainsFunc(linked.closure, func(m *siteLinked) bool { return paths[m.path] }) {
			return true
		}
	}

	return false
}

// siteCheck links every file of v, then renders the pages that paths change,
// each with its own data: the errors, or the answer's affected pages.
func (a *apiCall) siteCheck(v, before *siteView, paths map[string]bool) (map[string]any, []string, error) {
	var errs []string
	for _, p := range slices.Sorted(maps.Keys(v.files)) {
		if p == "theme.css" {
			continue
		}
		if _, err := a.c.linkFile(v, p); err != nil && !slices.Contains(errs, err.Error()) {
			errs = append(errs, err.Error())
		}
	}
	for _, p := range slices.Sorted(maps.Keys(v.files)) {
		if !strings.HasPrefix(p, "forms/") || len(errs) > 0 {
			continue
		}
		m := siteFormPath.FindStringSubmatch(p)
		if m == nil {
			errs = append(errs, p+": a form is forms/{name}.tsx, name in lowercase letters, digits and -")

			continue
		}
		if _, err := a.c.siteForm(a, v, m[1]); err != nil {
			errs = append(errs, err.Error())
		}
	}
	if len(errs) > 0 {
		return nil, errs, nil
	}
	errs, warnings, isTyped, err := a.siteTypeCheck(v, before)
	if err != nil || len(errs) > 0 {
		return nil, errs, err
	}
	if _, err := a.c.siteCSS(a, v); err != nil {
		return nil, []string{err.Error()}, nil
	}
	pages, err := pagesQuery().OrderBy("id").Get[PageRow](a)
	if err != nil {
		return nil, nil, err
	}
	renderer, err := a.c.newSiteRenderer()
	if err != nil {
		return nil, nil, err
	}
	affected, checked := 0, 0
	previews := []any{}
	texts := []any{}
	for i := range pages {
		page := &pages[i]
		// A page only the old files drew (its code is deleted) changes too.
		isAffected := slices.ContainsFunc(a.locales.active, func(l string) bool {
			return paths["theme.css"] && len(v.files) > 0 && a.siteUses(v, page, l, map[string]bool{}) ||
				a.siteUses(v, page, l, paths) || a.siteUses(before, page, l, paths)
		})
		if !isAffected {
			continue
		}
		affected++
		// One bad file fails every page the same way: a few errors are enough.
		if checked == siteCheckedPages || len(errs) >= 3 {
			continue
		}
		checked++
		for _, locale := range a.locales.active {
			_, logs, err := a.siteRender(renderer, v, page, locale)
			if err != nil {
				errs = append(errs, fmt.Sprintf("page %d (%s): %v", page.ID, locale, err))

				continue
			}
			text, err := a.siteTextOf(renderer, v, page, locale)
			if err != nil {
				errs = append(errs, fmt.Sprintf("page %d (%s): its markdown: %v", page.ID, locale, err))

				continue
			}
			if checked <= siteDiffedPages {
				// The files before may be broken by the host's change: then all of the text is new.
				old, _ := a.siteTextOf(renderer, before, page, locale)
				if change := siteTextChange(old, text); change != nil {
					change["page"], change["locale"] = page.ID, locale
					texts = append(texts, change)
				}
			}
			for _, l := range logs {
				warnings = append(warnings, fmt.Sprintf("page %d (%s): %s", page.ID, locale, truncateRunes(l, 300)))
			}
		}
		if len(previews) < 5 {
			links, err := a.siteDraftLinks(page)
			if err != nil {
				return nil, nil, err
			}
			previews = append(previews, map[string]any{"page": page.ID, "urls": links})
		}
	}

	return map[string]any{"pages_affected": affected, "pages_checked": checked, "previews": previews, "warnings": orEmpty(warnings), "types_checked": isTyped,
		"text_changes": texts}, errs, nil
}

// siteRender is the page's HTML with the files of v, and what React logged. A
// panic of the host's own code is the page's error, not the check's end.
func (a *apiCall) siteRender(r *siteRenderer, v *siteView, page *PageRow, locale string) (html string, logs []string, err error) {
	defer recoverHost(&err)
	rc, err := a.siteContext(v, page, locale)
	if err != nil || rc == nil {
		return "", nil, err
	}
	code, err := a.c.sitePageCode(rc, page, pageBody(rc, page), false)
	if err != nil || code == nil || r == nil {
		return "", nil, err
	}

	return r.render(rc, code)
}

// siteTextOf is the page's text with the files of v.
func (a *apiCall) siteTextOf(r *siteRenderer, v *siteView, page *PageRow, locale string) (text *siteText, err error) {
	defer recoverHost(&err)
	rc, err := a.siteContext(v, page, locale)
	if err != nil || rc == nil {
		return nil, err
	}

	return a.c.siteText(rc, page, pageBody(rc, page), r)
}

func recoverHost(err *error) {
	if p := recover(); p != nil {
		*err = fmt.Errorf("the host's code panicked: %v", p)
	}
}

// siteContext renders page as the site does, with the files of v; nil when the
// page's source object is gone, which the site answers with a 404.
func (a *apiCall) siteContext(v *siteView, page *PageRow, locale string) (*ResolveContext, error) {
	rc := a.c.newResolveContext(a, Locales{Locale: locale, Fallback: a.locales.def, All: a.locales.active}, now(a)).forPage(page)
	rc.draftFiles = v
	source, ok, err := a.c.pageSource(rc, page)
	if err != nil || !ok {
		return nil, err
	}
	rc.source = source
	if types := a.c.typesOf(page); len(types) > 0 {
		rc.Fields = a.c.pageFields(rc, types, page)
	}

	return rc, nil
}

// siteDraftLinks are signed links to the page drawn with the draft files.
func (a *apiCall) siteDraftLinks(page *PageRow) (map[string]string, error) {
	languages, paths, def, err := a.c.previewLocales(a, page)
	if err != nil {
		return nil, err
	}
	out := map[string]string{}
	for _, l := range languages {
		path := (&url.URL{Path: a.c.urlPath(paths[l.Locale], l.Locale, def)}).EscapedPath()
		if out[l.Locale], err = urls.TemporarySignedURL(a, path, a.c.previewTTL(), url.Values{"draft": {"1"}}); err != nil {
			return nil, err
		}
	}

	return out, nil
}

// sitePreviewLinks is cms.files.preview: the draft links of the pages named.
func (a *apiCall) sitePreviewLinks() (apiAnswer, error) {
	ids, _ := a.input["pages"].([]any)
	if len(ids) == 0 || len(ids) > 50 {
		return siteRefused(422, "Name 1 to 50 page ids in pages."), nil
	}
	out, missing := []any{}, []string{}
	for _, raw := range ids {
		id, ok := asInteger(raw)
		page, err := firstRow[PageRow](a, pagesQuery().WhereEq("id", id))
		if err != nil {
			return apiAnswer{}, err
		}
		if !ok || page == nil {
			missing = append(missing, fmt.Sprint(raw))

			continue
		}
		links, err := a.siteDraftLinks(page)
		if err != nil {
			return apiAnswer{}, err
		}
		out = append(out, map[string]any{"page": page.ID, "urls": links})
	}
	if len(missing) > 0 {
		return siteRefused(404, "No page with id "+strings.Join(missing, ", ")+": list them with cms.pages.list."), nil
	}

	return apiJSON(200, map[string]any{"data": out}), nil
}

func (a *apiCall) sitePublish() (apiAnswer, error) {
	rows, err := siteDrafts(a)
	if err != nil {
		return apiAnswer{}, err
	}
	live, err := a.c.publishedSite(a)
	if err != nil {
		return apiAnswer{}, err
	}
	if live == nil {
		live = newSiteView(map[string]string{})
	}
	drafts := draftSources(rows)
	next, paths := maps.Clone(live.files), map[string]bool{}
	var unknown []string
	for _, p := range a.inputPaths() {
		source, isDraft := drafts[p]
		_, isLive := live.files[p]
		switch {
		case isDraft:
			next[p] = source
		case isLive:
			delete(next, p)
		default:
			unknown = append(unknown, p+": no such file")
		}
		paths[p] = true
	}
	if len(unknown) > 0 {
		return siteRefused(422, "Nothing was published.", unknown...), nil
	}
	changed, added, deleted := siteDiff(next, live.files)
	restChanged, restAdded, restDeleted := siteDiff(drafts, next)
	left := slices.Concat(restChanged, restAdded, restDeleted)
	if len(changed)+len(added)+len(deleted) == 0 {
		return siteRefused(422, "Nothing was published.", "paths names no draft that differs from the site; the drafts are: "+cmp.Or(strings.Join(left, ", "), "none")), nil
	}
	// The drafts were checked together when they were saved, a part of them was not.
	if len(left) > 0 {
		_, errs, err := a.siteCheck(newSiteView(next), live, paths)
		if err != nil {
			return apiAnswer{}, err
		}
		if len(errs) > 0 {
			return siteRefused(422, "Nothing was published.", append(errs, "These files were checked without the drafts you left out: "+strings.Join(left, ", "))...), nil
		}
	}
	note, _ := a.input["note"].(string)
	stale := errors.New("stale")
	id, err := a.siteRelease(next, live.files, note, func(ctx context.Context) error {
		// A release made since live was read is not in next: this one would undo it.
		ids, err := db.Table(tableSiteReleases).OrderByDesc("id").Limit(1).Pluck[int64](ctx, "id")
		if err == nil && len(ids) > 0 && ids[0] != live.release {
			return stale
		}

		return err
	})
	if errors.Is(err, stale) {
		return siteRefused(409, "Somebody published meanwhile; nothing was published. Try again."), nil
	}
	if err != nil {
		return apiAnswer{}, err
	}

	return apiJSON(200, map[string]any{"release": id, "changed": orEmpty(changed), "added": orEmpty(added), "deleted": orEmpty(deleted), "drafts_left": orEmpty(left)}), nil
}

// siteRelease records files as the newest release; also runs in its transaction.
func (a *apiCall) siteRelease(files, before map[string]string, note string, also func(context.Context) error) (int64, error) {
	manifest := map[string]string{}
	updated, added, deleted := siteDiff(files, before)
	changed := map[string]bool{}
	for _, p := range slices.Concat(updated, added, deleted) {
		changed[p] = true
	}
	var id int64
	err := db.Transaction(a, func(ctx context.Context) error {
		for path, source := range files {
			manifest[path] = blobHash(source)
			if _, err := db.Table(tableSiteBlobs).InsertOrIgnore(ctx, db.Values{"hash": manifest[path], "source": source}); err != nil {
				return err
			}
		}
		raw, err := json.Marshal(manifest)
		if err != nil {
			return err
		}
		if also != nil {
			if err := also(ctx); err != nil {
				return err
			}
		}
		id, err = db.Table(tableSiteReleases).InsertGetID(ctx, db.Values{"note": truncateRunes(note, 190), "manifest": string(raw), "created_at": now(ctx)})

		return err
	})
	if err == nil {
		a.c.modules.ssr.invalidate()
		a.c.store.content.bump(a)
		// The release stands without them; the next one tries again.
		if err := a.storeSiteTexts(changed); err != nil {
			report(a, err, "storing the texts of pages written as code")
		}
		a.c.store.content.bump(a)
	}

	return id, err
}

func (a *apiCall) siteReleases() (apiAnswer, error) {
	rows, err := db.Table(tableSiteReleases).OrderByDesc("id").Limit(20).Get[SiteReleaseRow](a)
	if err != nil {
		return apiAnswer{}, err
	}
	out := make([]any, 0, len(rows))
	for _, r := range rows {
		var manifest map[string]string
		_ = json.Unmarshal([]byte(r.Manifest), &manifest)
		out = append(out, map[string]any{"id": r.ID, "note": r.Note, "created_at": r.CreatedAt, "files": len(manifest)})
	}

	return apiJSON(200, map[string]any{"data": out}), nil
}

func (a *apiCall) siteRollback() (apiAnswer, error) {
	id, _ := asInteger(a.input["release"])
	row, err := firstRow[SiteReleaseRow](a, db.Table(tableSiteReleases).WhereEq("id", id))
	if err != nil {
		return apiAnswer{}, err
	}
	if row == nil {
		return siteRefused(404, "No such release: list them with cms.files.releases."), nil
	}
	rows, published, err := a.siteTree(a)
	if err != nil {
		return apiAnswer{}, err
	}
	if changed, added, deleted := siteDiff(draftSources(rows), published); a.input["discard_drafts"] != true && len(changed)+len(added)+len(deleted) > 0 {
		return siteRefused(409, "There are unpublished drafts a rollback would drop: publish them, or send discard_drafts.", slices.Concat(changed, added, deleted)...), nil
	}
	files, err := siteReleaseFiles(a, row)
	if err != nil {
		return apiAnswer{}, err
	}
	release, err := a.siteRelease(files, published, fmt.Sprintf("rollback to release %d", row.ID), func(ctx context.Context) error {
		for path, r := range rows {
			if _, ok := files[path]; !ok {
				if _, err := db.Table(tableSiteFiles).WhereEq("id", r.ID).Delete(ctx); err != nil {
					return err
				}
			}
		}
		for path, source := range files {
			r, exists := rows[path]
			var err error
			switch {
			case !exists:
				_, err = db.Table(tableSiteFiles).InsertGetID(ctx, db.Values{"path": path, "source": source, "lock_version": 0, "updated_at": now(ctx)})
			case r.Source != source:
				_, err = db.Table(tableSiteFiles).WhereEq("id", r.ID).Update(ctx, db.Values{"source": source, "lock_version": r.LockVersion + 1, "updated_at": now(ctx)})
			}
			if err != nil {
				return err
			}
		}

		return nil
	})
	if err != nil {
		return apiAnswer{}, err
	}

	return apiJSON(200, map[string]any{"release": release, "restored": row.ID}), nil
}
