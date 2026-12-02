package cms

import (
	"context"
	"slices"
	"strings"

	"github.com/DiVotek/tbtop-cms/go/cms/lang"
)

// RedirectInput is what an editor submits for a redirect. Locale "" applies
// to every locale.
type RedirectInput struct {
	Locale, From, To string
	Status           int
}

// RedirectError is a rejected save: the form field at fault and the reason,
// a key under redirects.validation.
type RedirectError struct {
	Field, Key string
}

func (e *RedirectError) Error() string { return lang.T(lang.Fallback, "redirects.validation."+e.Key) }

// Message is the reason in locale.
func (e *RedirectError) Message(locale string) string {
	return lang.T(lang.Bundled(locale), "redirects.validation."+e.Key)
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

// SaveRedirect validates in and stores it as a new redirect (id 0) or over
// id. The checks run in PHP's order: paths present, from local, to a local
// path or an allow-listed http(s) URL, status 301/302, from unused in its
// locale and not a page's path, no loop through the other redirects.
func (c *CMS) SaveRedirect(ctx context.Context, in RedirectInput, id int64) (int64, error) {
	row, err := c.checkRedirect(ctx, in, id)
	if err != nil {
		return 0, err
	}
	row.ID = id

	return c.store.saveRedirect(ctx, row)
}

func (c *CMS) checkRedirect(ctx context.Context, in RedirectInput, id int64) (RedirectRow, error) {
	from := normalizePath(in.From)
	rawTo := strings.TrimSpace(in.To)
	if from == "" || rawTo == "" {
		return RedirectRow{}, invalidRedirect("from_path", "paths_required")
	}
	if isExternal(from) {
		return RedirectRow{}, invalidRedirect("from_path", "from_not_external")
	}
	to := rawTo
	if !isExternal(rawTo) {
		to = normalizePath(rawTo)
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
// may not be saved there.
func (c *CMS) checkNotShadowing(ctx context.Context, row RedirectRow, _ int64) error {
	locales, err := c.redirectLocales(ctx, row.Locale)
	if err != nil {
		return err
	}
	for _, locale := range locales {
		if locale == nil {
			continue
		}
		if _, found, err := c.store.pageIDByPath(ctx, *locale, row.FromPath); err != nil || found {
			if err != nil {
				return err
			}

			return invalidRedirect("from_path", "from_shadows_page")
		}
	}

	return nil
}

// redirectLocales are the locales a row applies to: its own, else nil (the
// any-locale rows) and every language.
func (c *CMS) redirectLocales(ctx context.Context, locale *string) ([]*string, error) {
	if locale != nil {
		return []*string{locale}, nil
	}
	languages, err := c.store.languages(ctx)
	if err != nil {
		return nil, err
	}
	out := []*string{nil}
	for _, l := range languages {
		out = append(out, &l.Locale)
	}

	return out, nil
}

// checkAcyclic follows to through the stored redirects (the edited row left
// out) in every locale the new row applies to.
func (c *CMS) checkAcyclic(ctx context.Context, row RedirectRow, id int64) error {
	if isExternal(row.ToPath) {
		return nil
	}
	locales, err := c.redirectLocales(ctx, row.Locale)
	if err != nil {
		return err
	}
	for _, locale := range locales {
		if err := c.checkChain(ctx, row.FromPath, row.ToPath, locale, id); err != nil {
			return err
		}
	}

	return nil
}

func (c *CMS) checkChain(ctx context.Context, from, to string, locale *string, id int64) error {
	seen := []string{from}
	current := normalizePath(to)
	for range maxRedirectHops {
		if slices.Contains(seen, current) {
			return invalidRedirect("to_path", "loop")
		}
		others, err := c.otherRedirects(ctx, current, id)
		if err != nil {
			return err
		}
		var next *RedirectRow
		for i := range others {
			if sameLocale(others[i].Locale, locale) {
				next = &others[i]

				break
			}
		}
		if next == nil {
			for i := range others {
				if others[i].Locale == nil {
					next = &others[i]

					break
				}
			}
		}
		if next == nil || isExternal(next.ToPath) {
			return nil
		}
		seen = append(seen, current)
		current = normalizePath(next.ToPath)
	}

	return invalidRedirect("to_path", "chain_too_long")
}
