package cms

import (
	"cmp"
	"context"
	"errors"
	"net/url"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

/* A redirect whose from has a query ("index.php?product_id=5&route=product")
answers an address on that path that has all of its parameters, in any order
and among others. It goes before the pages and before the redirects without a
query; of two that fit, the one with more parameters wins. */

// redirectFrom is the one spelling of a redirect's from: redirectPath, with the
// query's parameters sorted.
func redirectFrom(from string) string {
	path, query, _ := strings.Cut(from, "?")
	path = redirectPath(path)
	if pairs := queryPairs(query); len(pairs) > 0 {
		return path + "?" + joinPairs(pairs)
	}

	return path
}

// queryPair is a parameter as redirects compare it, and as the browser sent it.
type queryPair struct{ canonical, raw string }

func queryPairs(query string) []queryPair {
	var pairs []queryPair
	for raw := range strings.SplitSeq(query, "&") {
		key, value, _ := strings.Cut(raw, "=")
		canonical := queryText(key)
		if canonical == "" {
			continue
		}
		if value = queryText(value); value != "" {
			canonical += "=" + value
		}
		pairs = append(pairs, queryPair{canonical, raw})
	}
	slices.SortStableFunc(pairs, func(a, b queryPair) int { return cmp.Compare(a.canonical, b.canonical) })

	return pairs
}

func joinPairs(pairs []queryPair) string {
	texts := make([]string, len(pairs))
	for i, p := range pairs {
		texts[i] = p.canonical
	}

	return strings.Join(texts, "&")
}

// queryText is a name or value decoded, but for what a query gives a meaning.
func queryText(text string) string {
	if decoded, err := url.QueryUnescape(text); err == nil {
		text = decoded
	}
	var b strings.Builder
	for i := 0; i < len(text); {
		r, size := utf8.DecodeRuneInString(text[i:])
		for _, c := range []byte(text[i : i+size]) {
			if (r == utf8.RuneError && size == 1) || !unicode.IsPrint(r) || strings.ContainsRune(" %&=#+", r) {
				writeEscaped(&b, c)
			} else {
				b.WriteByte(c)
			}
		}
		i += size
	}

	return b.String()
}

// maxQueryPairs bounds the froms asked for: 2^n of them.
const maxQueryPairs = 10

// adParams are what ads and newsletters add to any address.
var adParams = []string{"utm_", "gclid", "gbraid", "wbraid", "gad_", "msclkid", "ttclid", "fbclid", "yclid"}

// redirectCandidate is a from that fits an address, and the parameters it names.
type redirectCandidate struct {
	from  string
	named []queryPair
}

// redirectCandidates are the froms with a query that fit path?query.
func redirectCandidates(path, query string) []redirectCandidate {
	pairs := queryPairs(query)
	if len(pairs) > maxQueryPairs {
		pairs = slices.DeleteFunc(pairs, func(p queryPair) bool {
			return slices.ContainsFunc(adParams, func(ad string) bool { return strings.HasPrefix(p.canonical, ad) })
		})
		pairs = pairs[:min(len(pairs), maxQueryPairs)]
	}
	var out []redirectCandidate
	for mask := uint(1); mask < 1<<len(pairs); mask++ {
		var named []queryPair
		for i, p := range pairs {
			if mask&(1<<i) != 0 {
				named = append(named, p)
			}
		}
		out = append(out, redirectCandidate{from: path + "?" + joinPairs(named), named: named})
	}

	return out
}

// restOf is query as sent, without the named parameters.
func restOf(query string, named []queryPair) string {
	named = slices.Clone(named)
	var rest []string
	for raw := range strings.SplitSeq(query, "&") {
		if i := slices.IndexFunc(named, func(p queryPair) bool { return p.raw == raw }); i >= 0 {
			named = slices.Delete(named, i, i+1)
		} else if raw != "" {
			rest = append(rest, raw)
		}
	}

	return strings.Join(rest, "&")
}

// redirectHop is a redirect that answers an address, and the query it carries on.
type redirectHop struct {
	row  RedirectRow
	rest string
}

// queryRedirect is the redirect with a query that answers path?query in locale
// (nil: the rows of any language alone), except left out; nil for none.
func (c *CMS) queryRedirect(ctx context.Context, path, query string, locale *string, except int64) (*redirectHop, error) {
	candidates := redirectCandidates(path, query)
	if len(candidates) == 0 {
		return nil, nil
	}
	froms := make([]any, len(candidates))
	named := make(map[string][]queryPair, len(candidates))
	for i, candidate := range candidates {
		froms[i], named[candidate.from] = candidate.from, candidate.named
	}
	rows, err := c.store.redirectsFrom(ctx, froms...)
	if err != nil {
		return nil, err
	}
	rows = redirectsIn(rows, locale, except)
	if len(rows) == 0 {
		return nil, nil
	}
	// The locale's own rows come first, and the first of equals stays.
	best := slices.MaxFunc(rows, func(a, b RedirectRow) int { return cmp.Compare(len(named[a.FromPath]), len(named[b.FromPath])) })

	return &redirectHop{best, restOf(query, named[best.FromPath])}, nil
}

// plainRedirect is the redirect from path, whatever the query: the locale's own
// row wins over an any-locale one.
func (c *CMS) plainRedirect(ctx context.Context, path string, locale *string, except int64) (*RedirectRow, error) {
	rows, err := c.store.redirectsFrom(ctx, path)
	if rows = redirectsIn(rows, locale, except); err != nil || len(rows) == 0 {
		return nil, err
	}

	return &rows[0], nil
}

// redirectsIn are the rows that answer in locale, its own first.
func redirectsIn(rows []RedirectRow, locale *string, except int64) []RedirectRow {
	rows = slices.DeleteFunc(rows, func(r RedirectRow) bool {
		return except != 0 && r.ID == except || r.Locale != nil && !sameLocale(r.Locale, locale)
	})
	slices.SortStableFunc(rows, func(a, b RedirectRow) int {
		switch {
		case a.Locale != nil && b.Locale == nil:
			return -1
		case a.Locale == nil && b.Locale != nil:
			return 1
		}

		return 0
	})

	return rows
}

// redirectAt is the redirect a visitor sent to to gets there.
func (c *CMS) redirectAt(ctx context.Context, to redirectTarget, except int64) (*redirectHop, error) {
	if hop, err := c.queryRedirect(ctx, to.path, to.query, to.locale, except); hop != nil || err != nil {
		return hop, err
	}
	row, err := c.plainRedirect(ctx, to.path, to.locale, except)
	if err != nil || row == nil {
		return nil, err
	}

	return &redirectHop{*row, to.query}, nil
}

// redirectTarget is where a redirect leads: a path of the site in locale, or
// external, a URL elsewhere.
type redirectTarget struct {
	external, path, query, fragment string
	locale                          *string
}

const maxRedirectHops = 10

var (
	errRedirectLoop  = errors.New("cms: the redirects lead back to where they began")
	errRedirectChain = errors.New("cms: too many redirects in a row")
)

// followRedirects is where first and the redirects after it lead; next is the
// one at a target, nil when the visitor stays. The parameters a redirect names
// stay behind, the rest of the query goes on; a target with its own query keeps
// that.
func followRedirects(first *redirectHop, locale *string, languages []LanguageRow, next func(redirectTarget) (*redirectHop, error)) (redirectTarget, error) {
	seen := map[int64]bool{first.row.ID: true}
	hop := first
	for range maxRedirectHops {
		if isExternal(hop.row.ToPath) {
			return redirectTarget{external: hop.row.ToPath, query: hop.rest}, nil
		}
		path, query, fragment := cutURL(redirectPath(hop.row.ToPath))
		if prefix, rest := localePrefix(path, languages); prefix != "" {
			path, locale = rest, &prefix
		}
		if query == "" {
			query = hop.rest
		}
		to := redirectTarget{path: path, query: query, fragment: fragment, locale: locale}
		after, err := next(to)
		if err != nil || after == nil {
			return to, err
		}
		if seen[after.row.ID] {
			return redirectTarget{}, errRedirectLoop
		}
		seen[after.row.ID] = true
		hop = after
	}

	return redirectTarget{}, errRedirectChain
}

// answers is whether a redirect from from answers path?query.
func answers(from, path, query string) bool {
	return from == path || slices.ContainsFunc(redirectCandidates(path, query), func(r redirectCandidate) bool { return r.from == from })
}

// localePrefix splits a path written with a language's prefix ("uk/pro-nas");
// "" for the language when it has none.
func localePrefix(path string, languages []LanguageRow) (locale, rest string) {
	first, rest, _ := strings.Cut(path, "/")
	for _, l := range languages {
		if l.IsFrontendActive && l.Locale == first {
			return l.Locale, rest
		}
	}

	return "", path
}

// cutURL splits a target into its path, query and fragment ("" or "#…").
func cutURL(target string) (path, query, fragment string) {
	if i := strings.IndexByte(target, '#'); i >= 0 {
		target, fragment = target[:i], target[i:]
	}
	path, query, _ = strings.Cut(target, "?")

	return path, query, fragment
}
