package cms

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"

	"go.laravel.com/db"
)

/* Reading the page references index: the pages that pick a page through a pages
field ("which articles carry this tag"), and paged archives of them or of a
page's children. */

// PageQueryKey is the query parameter a paged archive reads its page
// number from (?page=2).
const PageQueryKey = "page"

// defaultPerPage is a paged archive's page size when Paging leaves it 0.
const defaultPerPage = 20

var pageNumberPattern = regexp.MustCompile(`^[1-9][0-9]{0,8}$`)

// errPastLastPage is a paged archive of the rendered page asked for a page
// after its last: the page answers 404.
var errPastLastPage = errors.New("tbtop-cms: page number past the archive's last page")

// Paging is one page of an archive.
type Paging struct {
	// From keeps only pages whose type or subtype is this key; "" keeps any.
	From string
	// PerPage is the page size; 0 is 20.
	PerPage int
	// Page is the page number; 0 reads ?page= of the request when the archive
	// is the rendered page's own, else 1.
	Page int
}

// Pagination is where a paged list stands.
type Pagination struct {
	Page    int `json:"page"`
	Pages   int `json:"pages"`
	Total   int `json:"total"`
	PerPage int `json:"perPage"`
}

// PagedPages is one page of live pages.
type PagedPages struct {
	Pages      []PageRow  `json:"pages"`
	Pagination Pagination `json:"pagination"`
}

// PagedLinks is one page of live pages as {id, name, url} links, ready for
// page.fields.
type PagedLinks struct {
	Items      []PageRef  `json:"items"`
	Pagination Pagination `json:"pagination"`
}

// paging is what the request's paged archives recorded: the rendered page, and
// which page of how many its own archive shows.
type paging struct {
	mu       sync.Mutex
	rendered int64
	listed   bool
	page     int
	pages    int
	// noindex: a block asked to keep the rendered page out of the index.
	noindex bool
}

func (p *paging) setRendered(id int64) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.rendered == 0 {
		p.rendered = id
	}
}

func (p *paging) renderedID() int64 {
	p.mu.Lock()
	defer p.mu.Unlock()

	return p.rendered
}

func (p *paging) markNoIndex() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.noindex = true
}

func (p *paging) noIndexed() bool {
	p.mu.Lock()
	defer p.mu.Unlock()

	return p.noindex
}

func (p *paging) record(page, pages int) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.listed, p.page, p.pages = true, page, pages
}

// pagedSeo gives page 2 and on of the rendered page's own archive a ?page=N
// canonical and og:url, and marks it paged, which keeps hreflang, x-default
// and og:locale:alternate out of the head: the alternates name the other
// languages' first pages, which Google reads as a broken set. They are not
// moved to the same page number: an archive of pages has it in every language,
// but a block's own list ([ResolveContext.Paginate]) may not. The alternates
// themselves stay in the prop: a language switcher leads to those first pages.
// A page past the last is errPastLastPage. A page that listed nothing paged
// keeps the plain canonical.
func (p *paging) pagedSeo(seo map[string]any) error {
	p.mu.Lock()
	listed, page, pages := p.listed, p.page, p.pages
	p.mu.Unlock()
	if !listed || page == 1 {
		return nil
	}
	if page > pages {
		return errPastLastPage
	}
	for _, key := range []string{"canonical", "ogUrl"} {
		if s, ok := seo[key].(string); ok && !strings.Contains(s, "?") {
			seo[key] = s + "?" + PageQueryKey + "=" + strconv.Itoa(page)
		}
	}
	seo["paged"], seo["xDefault"], seo["ogLocaleAlternates"] = true, nil, []any{}

	return nil
}

// refKey is one reverse lookup: the pages whose field holds target.
type refKey struct {
	target int64
	field  string
}

// refSource reads the reverse lookups of a wave in one query.
var refSource = NewSource(func(ctx context.Context, keys []refKey) (map[refKey][]int64, error) {
	targets := make([]int64, 0, len(keys))
	asked := map[refKey]bool{}
	for _, k := range keys {
		asked[k] = true
		if !slices.Contains(targets, k.target) {
			targets = append(targets, k.target)
		}
	}
	rows, err := db.Table(tablePageRefs).Select("page_id", "field", "target_id").WhereIn("target_id", targets).OrderBy("id").Get[struct {
		PageID   int64  `db:"page_id"`
		Field    string `db:"field"`
		TargetID int64  `db:"target_id"`
	}](ctx)
	if err != nil {
		return nil, err
	}
	out := map[refKey][]int64{}
	for _, k := range keys {
		out[k] = []int64{}
	}
	for _, r := range rows {
		k := refKey{r.TargetID, r.Field}
		if asked[k] && !slices.Contains(out[k], r.PageID) {
			out[k] = append(out[k], r.PageID)
		}
	}

	return out, nil
})

// ReferencedBy are the live pages whose type field field picks page (the
// articles tagged with it), optionally only those whose type or subtype is
// from; by sort order, then name in this locale (natural order), then id. A
// nil page has none. The lookups of a wave go out in one query, so a list of
// tags each asking for its articles reads the index once.
func (rc *ResolveContext) ReferencedBy(page *PageRow, field, from string) ([]PageRow, error) {
	if page == nil {
		return []PageRow{}, nil
	}
	ids, _, err := rc.Load(refSource, refKey{page.ID, field})
	if err != nil {
		return nil, err
	}
	found, err := rc.LoadMany(pageSource, ids)
	if err != nil {
		return nil, err
	}
	out := []PageRow{}
	for _, id := range ids {
		if p := found[id]; p != nil && p.IsLive(rc.now) && isOfType(p, from) {
			out = append(out, *p)
		}
	}
	rc.sortListed(out)

	return out, nil
}

// ReferencedByLinks is ReferencedBy as the {id, name, url} list a pages
// field resolves to; a page with no name or no slug in the locale is left out.
func (rc *ResolveContext) ReferencedByLinks(page *PageRow, field, from string) ([]PageRef, error) {
	pages, err := rc.ReferencedBy(page, field, from)
	if err != nil {
		return nil, err
	}

	return rc.pageLinks(pages)
}

// ReferencedByPaged is one page of ReferencedBy for an archive (a tag page's
// articles): newest first by published_at (none last, then id). Listing the
// rendered page's own archive by the request's ?page= gives page 2 and on a
// ?page=N canonical, and a number past the last page answers 404.
func (rc *ResolveContext) ReferencedByPaged(page *PageRow, field string, p Paging) (PagedPages, error) {
	if page == nil {
		return emptyPaged(p)
	}
	ids, err := rc.refCandidates(page.ID, field)
	if err != nil {
		return PagedPages{}, err
	}

	return rc.takePaged(ids, page, p)
}

// ReferencedByLinksPaged is ReferencedByPaged with the pages as links.
func (rc *ResolveContext) ReferencedByLinksPaged(page *PageRow, field string, p Paging) (PagedLinks, error) {
	paged, err := rc.ReferencedByPaged(page, field, p)
	if err != nil {
		return PagedLinks{}, err
	}

	return rc.linksOf(paged)
}

// ChildrenPaged is one page of the live children of page (a category's
// articles), optionally only those whose type or subtype is p.From; order,
// ?page= and canonical as ReferencedByPaged.
func (rc *ResolveContext) ChildrenPaged(page *PageRow, p Paging) (PagedPages, error) {
	if page == nil {
		return emptyPaged(p)
	}
	rows, err := db.Table(tablePages).Select("id").WhereNull("deleted_at").WhereEq("parent_id", page.ID).Get[struct {
		ID int64 `db:"id"`
	}](rc)
	if err != nil {
		return PagedPages{}, err
	}
	ids := make([]int64, len(rows))
	for i, r := range rows {
		ids[i] = r.ID
	}

	return rc.takePaged(ids, page, p)
}

// ChildrenLinksPaged is ChildrenPaged with the pages as links.
func (rc *ResolveContext) ChildrenLinksPaged(page *PageRow, p Paging) (PagedLinks, error) {
	paged, err := rc.ChildrenPaged(page, p)
	if err != nil {
		return PagedLinks{}, err
	}

	return rc.linksOf(paged)
}

// refCandidates are the ids of the pages whose field picks target, live or not.
func (rc *ResolveContext) refCandidates(target int64, field string) ([]int64, error) {
	ids, _, err := rc.Load(refSource, refKey{target, field})

	return ids, err
}

// pagedRow is what an archive orders and filters by.
type pagedRow struct {
	ID          int64      `db:"id"`
	Type        string     `db:"type"`
	Subtype     *string    `db:"subtype"`
	Status      string     `db:"status"`
	PublishedAt *time.Time `db:"published_at"`
	UnpublishAt *time.Time `db:"unpublish_at"`
}

// takePaged is one page of the live pages among ids.
func (rc *ResolveContext) takePaged(ids []int64, owner *PageRow, p Paging) (PagedPages, error) {
	perPage := cmp.Or(p.PerPage, defaultPerPage)
	if perPage < 1 {
		return PagedPages{}, fmt.Errorf("tbtop-cms: a paged archive needs PerPage of at least 1, got %d", p.PerPage)
	}
	rendered := rc.paging.renderedID()
	// ?page= belongs to the rendered page's own archive; a sidebar listing
	// another page's archive starts at 1.
	own := rendered == 0 || rendered == owner.ID
	number := p.Page
	if number < 1 {
		number = 1
		if p.Page == 0 && own {
			number = rc.requestedPage()
		}
	}
	var live []pagedRow
	if len(ids) > 0 {
		rows, err := db.Table(tablePages).Select("id", "type", "subtype", "status", "published_at", "unpublish_at").
			WhereNull("deleted_at").WhereIn("id", ids).Get[pagedRow](rc)
		if err != nil {
			return PagedPages{}, err
		}
		for _, r := range rows {
			row := PageRow{Type: r.Type, Subtype: r.Subtype, Status: r.Status, PublishedAt: r.PublishedAt, UnpublishAt: r.UnpublishAt}
			if row.IsLive(rc.now) && isOfType(&row, p.From) {
				live = append(live, r)
			}
		}
	}
	slices.SortFunc(live, func(a, b pagedRow) int {
		if c := compareNewest(a.PublishedAt, b.PublishedAt); c != 0 {
			return c
		}

		return cmp.Compare(b.ID, a.ID)
	})
	total := len(live)
	pages := max(1, (total+perPage-1)/perPage)
	start := min((number-1)*perPage, total)
	window := live[start:min(start+perPage, total)]
	pageIDs := make([]int64, len(window))
	for i, r := range window {
		pageIDs[i] = r.ID
	}
	found, err := rc.LoadMany(pageSource, pageIDs)
	if err != nil {
		return PagedPages{}, err
	}
	out := []PageRow{}
	for _, id := range pageIDs {
		if row := found[id]; row != nil {
			out = append(out, *row)
		}
	}
	if p.Page == 0 && rendered != 0 && own {
		rc.paging.record(number, pages)
	}

	return PagedPages{Pages: out, Pagination: Pagination{Page: number, Pages: pages, Total: total, PerPage: perPage}}, nil
}

// requestedPage is ?page= when it is a positive integer, else 1.
func (rc *ResolveContext) requestedPage() int {
	raw := rc.Query(PageQueryKey)
	if !pageNumberPattern.MatchString(raw) {
		return 1
	}
	n, _ := strconv.Atoi(raw)

	return n
}

func emptyPaged(p Paging) (PagedPages, error) {
	perPage := cmp.Or(p.PerPage, defaultPerPage)
	if perPage < 1 {
		return PagedPages{}, fmt.Errorf("tbtop-cms: a paged archive needs PerPage of at least 1, got %d", p.PerPage)
	}

	return PagedPages{Pages: []PageRow{}, Pagination: Pagination{Page: 1, Pages: 1, Total: 0, PerPage: perPage}}, nil
}

func (rc *ResolveContext) linksOf(paged PagedPages) (PagedLinks, error) {
	items, err := rc.pageLinks(paged.Pages)
	if err != nil {
		return PagedLinks{}, err
	}

	return PagedLinks{Items: items, Pagination: paged.Pagination}, nil
}

// pageLinks are pages as {id, name, url} in this locale; a page with no name or
// no slug here is left out.
func (rc *ResolveContext) pageLinks(pages []PageRow) ([]PageRef, error) {
	ids := make([]int64, len(pages))
	for i, p := range pages {
		ids[i] = p.ID
	}
	if _, err := rc.LoadMany(pathSource, ids); err != nil {
		return nil, err
	}
	out := []PageRef{}
	for i := range pages {
		page := &pages[i]
		name := pageName(page, rc.Locales.Locale, rc.Locales.Fallback)
		url, ok := rc.PageURL(page.ID)
		if name == "" || !ok {
			continue
		}
		out = append(out, PageRef{ID: strconv.FormatInt(page.ID, 10), Name: name, URL: url})
	}

	return out, nil
}

// isOfType: any page for "", else a page whose type or subtype is from.
func isOfType(p *PageRow, from string) bool {
	return from == "" || p.Type == from || (p.Subtype != nil && *p.Subtype == from)
}

// compareNewest orders the later time first and a missing one last.
func compareNewest(a, b *time.Time) int {
	switch {
	case a == nil && b == nil:
		return 0
	case a == nil:
		return 1
	case b == nil:
		return -1
	}

	return b.Compare(*a)
}

// naturalCompareFold is a natural sort: case-insensitive, runs
// of digits by their value ("item 2" before "item 10").
func naturalCompareFold(a, b string) int {
	ra, rb := []rune(strings.ToLower(a)), []rune(strings.ToLower(b))
	i, j := 0, 0
	for i < len(ra) && j < len(rb) {
		if unicode.IsDigit(ra[i]) && unicode.IsDigit(rb[j]) {
			si := i
			for i < len(ra) && unicode.IsDigit(ra[i]) {
				i++
			}
			sj := j
			for j < len(rb) && unicode.IsDigit(rb[j]) {
				j++
			}
			na := strings.TrimLeft(string(ra[si:i]), "0")
			nb := strings.TrimLeft(string(rb[sj:j]), "0")
			if c := cmp.Compare(len(na), len(nb)); c != 0 {
				return c
			}
			if c := strings.Compare(na, nb); c != 0 {
				return c
			}

			continue
		}
		if c := cmp.Compare(ra[i], rb[j]); c != 0 {
			return c
		}
		i++
		j++
	}

	return cmp.Compare(len(ra)-i, len(rb)-j)
}

// RequestedPage is ?page= of the request when it is a positive integer, else 1:
// the page a block that pages its own list (not pages: products, entries)
// shows.
func (rc *ResolveContext) RequestedPage() int { return rc.requestedPage() }

// Paginate tells the cms that the rendered page's own list shows page of pages,
// as ChildrenPaged does for pages: page 2 and on get a ?page=N canonical, a
// page past the last answers 404. A block resolving on another page (a layout,
// a shared block of a listing elsewhere) records nothing.
func (rc *ResolveContext) Paginate(page, pages int) {
	if rc.Page == nil || rc.paging.renderedID() != rc.Page.ID {
		return
	}
	rc.paging.record(page, max(1, pages))
}

// NoIndex keeps the rendered page out of search indexes for this request
// (robots noindex), its canonical left as it is: a block that narrows its
// list by the query (a filter) calls it, so each filtered variant of the
// page is not indexed beside the page itself. A block resolving on another
// page (a layout, a shared block) changes nothing.
func (rc *ResolveContext) NoIndex() {
	if rc.Page == nil || rc.paging.renderedID() != rc.Page.ID {
		return
	}
	rc.paging.markNoIndex()
}
