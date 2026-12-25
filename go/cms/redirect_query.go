package cms

import (
	"cmp"
	"context"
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

// queryRedirect is the redirect with a query that answers path?query, of the
// rows fits lets in; nil for none.
func (c *CMS) queryRedirect(ctx context.Context, path, query string, fits func(RedirectRow) bool) (*redirectHop, error) {
	candidates := redirectCandidates(path, query)
	if len(candidates) == 0 {
		return nil, nil
	}
	froms := make([]any, len(candidates))
	byFrom := make(map[string]redirectCandidate, len(candidates))
	for i, candidate := range candidates {
		froms[i], byFrom[candidate.from] = candidate.from, candidate
	}
	rows, err := c.store.redirectsFromAny(ctx, froms)
	if err != nil {
		return nil, err
	}
	rows = slices.DeleteFunc(rows, func(r RedirectRow) bool { return !fits(r) })
	if len(rows) == 0 {
		return nil, nil
	}
	best := slices.MaxFunc(rows, func(a, b RedirectRow) int {
		own := func(r RedirectRow) int {
			if r.Locale == nil {
				return 0
			}

			return 1
		}

		return cmp.Or(cmp.Compare(len(byFrom[a.FromPath].named), len(byFrom[b.FromPath].named)), cmp.Compare(own(a), own(b)))
	})

	return &redirectHop{best, restOf(query, byFrom[best.FromPath].named)}, nil
}

// answersIn lets in the rows that answer in locale.
func answersIn(locale string) func(RedirectRow) bool {
	return func(r RedirectRow) bool { return r.Locale == nil || *r.Locale == locale }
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
