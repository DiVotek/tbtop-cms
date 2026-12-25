package cms

import (
	"context"
	"errors"
	"slices"
	"strings"

	"github.com/DiVotek/tbtop-cms/go/cms/lang"
)

// RedirectInput is what an editor submits for a redirect. Locale "" applies
// to every locale; a From with a language's prefix ("/uk/stara") is that
// language's. A From with a query ("/index.php?route=product&product_id=5")
// answers the addresses on its path that have all of these parameters, whatever
// others they have, and before a page there does; those it names are not
// carried to To.
type RedirectInput struct {
	Locale, From, To string
	Status           int
}

// RedirectError is a rejected save: the form field at fault and the reason,
// a key under redirects.validation.
type RedirectError struct {
	Field, Key string
}

// Error implements error.
func (e *RedirectError) Error() string {
	return lang.T(nil, lang.Fallback, "redirects.validation."+e.Key)
}

// Message is the reason in locale, through ctx's translations.
func (e *RedirectError) Message(ctx context.Context, locale string) string {
	return lang.T(ctx, locale, "redirects.validation."+e.Key)
}

func invalidRedirect(field, key string) error {
	return &RedirectError{Field: field, Key: key}
}

// schemeAndHost are the scheme and lower-cased host of an absolute URL
// (//host has no scheme).
func schemeAndHost(url string) (scheme, host string) {
	rest := strings.TrimLeft(url, "/")
	if s, r, ok := strings.Cut(url, "://"); ok {
		scheme, rest = s, r
	}
	authority := rest
	if i := strings.IndexAny(rest, "/?#"); i >= 0 {
		authority = rest[:i]
	}
	if i := strings.LastIndex(authority, "@"); i >= 0 {
		authority = authority[i+1:]
	}
	host, _, _ = strings.Cut(authority, ":")

	return scheme, strings.ToLower(host)
}

// ErrNotFound is the error a cms call answers for a record that is not
// there (SaveRedirect over an id no redirect has); test it with errors.Is.
var ErrNotFound = errors.New("cms: record not found")

// SaveRedirect validates in and stores it as a new redirect (id 0) or over id;
// an id no redirect has is ErrNotFound, checked first. The checks run in this
// order: paths present, from local, with no fragment and in Locale's language,
// to a local path or an allow-listed http(s)
// URL, status 301/302, from unused in its locale and not a page's path, no loop
// through the other redirects.
func (c *CMS) SaveRedirect(ctx context.Context, in RedirectInput, id int64) (int64, error) {
	if id != 0 {
		existing, err := c.store.redirectByID(ctx, id)
		if err != nil {
			return 0, err
		}
		if existing == nil {
			return 0, ErrNotFound
		}
	}
	row, err := c.checkRedirect(ctx, in, id)
	if err != nil {
		return 0, err
	}
	row.ID = id

	return c.store.saveRedirect(ctx, row)
}

func (c *CMS) checkRedirect(ctx context.Context, in RedirectInput, id int64) (RedirectRow, error) {
	from := redirectFrom(in.From)
	rawTo := strings.TrimSpace(in.To)
	if from == "" || rawTo == "" {
		return RedirectRow{}, invalidRedirect("from_path", "paths_required")
	}
	if isExternal(from) {
		return RedirectRow{}, invalidRedirect("from_path", "from_not_external")
	}
	if strings.Contains(in.From, "#") {
		return RedirectRow{}, invalidRedirect("from_path", "from_fragment")
	}
	languages, err := c.store.languages(ctx)
	if err != nil {
		return RedirectRow{}, err
	}
	if prefix, rest := localePrefix(from, languages); prefix != "" {
		if in.Locale != "" && in.Locale != prefix {
			return RedirectRow{}, invalidRedirect("from_path", "from_other_locale")
		}
		from, in.Locale = rest, prefix
	}
	to := rawTo
	if !isExternal(rawTo) {
		to = redirectPath(rawTo)
	}
	if err := c.checkRedirectTarget(to); err != nil {
		return RedirectRow{}, err
	}
	if in.Status != 301 && in.Status != 302 {
		return RedirectRow{}, invalidRedirect("status_code", "status_invalid")
	}
	row := RedirectRow{FromPath: from, ToPath: to, StatusCode: in.Status}
	if in.Locale != "" {
		locale := in.Locale
		row.Locale = &locale
	}
	for _, check := range []func(context.Context, RedirectRow, int64) error{
		c.checkRedirectUnique, c.checkNotShadowing, c.checkAcyclic,
	} {
		if err := check(ctx, row, id); err != nil {
			return RedirectRow{}, err
		}
	}

	return row, nil
}

func (c *CMS) checkRedirectTarget(to string) error {
	if !isExternal(to) {
		return nil
	}
	scheme, host := schemeAndHost(strings.ReplaceAll(to, `\`, "/"))
	if (scheme != "http" && scheme != "https") || host == "" {
		return invalidRedirect("to_path", "to_invalid_url")
	}
	if !slices.ContainsFunc(c.cfg.AllowedExternalHosts, func(h string) bool { return strings.EqualFold(h, host) }) {
		return invalidRedirect("to_path", "to_host_not_allowlisted")
	}

	return nil
}

func sameLocale(a, b *string) bool {
	return (a == nil && b == nil) || (a != nil && b != nil && *a == *b)
}

func (c *CMS) otherRedirects(ctx context.Context, from string, id int64) ([]RedirectRow, error) {
	rows, err := c.store.redirectsFrom(ctx, from)

	return slices.DeleteFunc(rows, func(r RedirectRow) bool { return id != 0 && r.ID == id }), err
}

func (c *CMS) checkRedirectUnique(ctx context.Context, row RedirectRow, id int64) error {
	others, err := c.otherRedirects(ctx, row.FromPath, id)
	if err != nil {
		return err
	}
	if slices.ContainsFunc(others, func(r RedirectRow) bool { return sameLocale(r.Locale, row.Locale) }) {
		return invalidRedirect("from_path", "from_taken")
	}

	return nil
}

// checkNotShadowing: a redirect never fires on a path a page answers, so it
// may not be saved there. An any-locale row is checked against every
// locale's slugs.
func (c *CMS) checkNotShadowing(ctx context.Context, row RedirectRow, _ int64) error {
	taken, err := c.store.slugPathTaken(ctx, row.Locale, row.FromPath)
	if err != nil {
		return err
	}
	if taken {
		return invalidRedirect("from_path", "from_shadows_page")
	}

	return nil
}

// checkAcyclic follows to through the stored redirects (the edited row left
// out) in every locale the new row applies to.
func (c *CMS) checkAcyclic(ctx context.Context, row RedirectRow, id int64) error {
	if isExternal(row.ToPath) {
		return nil
	}
	locales := []*string{row.Locale}
	if row.Locale == nil {
		// The any-locale chain, then each locale a stored redirect is
		// specific to.
		stored, err := c.store.redirectLocales(ctx)
		if err != nil {
			return err
		}
		for _, l := range stored {
			locales = append(locales, &l)
		}
	}
	for _, locale := range locales {
		if err := c.checkChain(ctx, row.FromPath, row.ToPath, row.Locale, locale, id); err != nil {
			return err
		}
	}

	return nil
}

// checkChain follows to as a visitor in locale would, the new row (from) in
// place and id left out.
func (c *CMS) checkChain(ctx context.Context, from, to string, own, locale *string, id int64) error {
	languages, err := c.store.languages(ctx)
	if err != nil {
		return err
	}
	seen := map[int64]bool{}
	for range maxRedirectHops {
		path, query, _ := cutURL(redirectPath(to))
		if prefix, rest := localePrefix(path, languages); prefix != "" {
			path, locale = rest, &prefix
		}
		if (own == nil || sameLocale(own, locale)) && answers(from, path, query) {
			return invalidRedirect("to_path", "loop")
		}
		next, err := c.chainNext(ctx, path, query, locale, id)
		if err != nil {
			return err
		}
		if next == nil || isExternal(next.ToPath) {
			return nil
		}
		if seen[next.ID] {
			return invalidRedirect("to_path", "loop")
		}
		seen[next.ID] = true
		to = next.ToPath
	}

	return invalidRedirect("to_path", "chain_too_long")
}

// answers is whether a redirect from from answers path?query.
func answers(from, path, query string) bool {
	return from == path || slices.ContainsFunc(redirectCandidates(path, query), func(r redirectCandidate) bool { return r.from == from })
}

func (c *CMS) chainNext(ctx context.Context, path, query string, locale *string, id int64) (*RedirectRow, error) {
	hop, err := c.queryRedirect(ctx, path, query, func(r RedirectRow) bool {
		return r.ID != id && (r.Locale == nil || sameLocale(r.Locale, locale))
	})
	if err != nil {
		return nil, err
	}
	if hop != nil {
		return &hop.row, nil
	}
	others, err := c.otherRedirects(ctx, path, id)
	if err != nil {
		return nil, err
	}
	for _, want := range []*string{locale, nil} {
		if i := slices.IndexFunc(others, func(r RedirectRow) bool { return sameLocale(r.Locale, want) }); i >= 0 {
			return &others[i], nil
		}
	}

	return nil, nil
}
