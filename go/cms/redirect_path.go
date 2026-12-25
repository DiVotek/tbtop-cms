package cms

import (
	"context"
	"log/slog"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"go.laravel.com/db"
	"go.laravel.com/schema"
)

// redirectPath is the one spelling redirects and the 404 log keep and compare
// a path in, whether an editor typed it or a browser sent it percent-encoded:
// "стара", "%D1%81…" and "%d1%81…" are the same path. Printable characters are
// decoded; what decoding would change the meaning of (/ ? # % \), spaces,
// control characters and bytes that are not UTF-8 stay %XX in upper case, so
// the result can be passed through again unchanged. A query or fragment in a
// target is left as written.
func redirectPath(path string) string {
	path = normalizePath(path)
	tail := ""
	if i := strings.IndexAny(path, "?#"); i >= 0 {
		path, tail = path[:i], path[i:]
	}
	raw := make([]byte, 0, len(path))
	escaped := make([]bool, 0, len(path))
	for i := 0; i < len(path); i++ {
		if path[i] == '%' && i+2 < len(path) && isHex(path[i+1]) && isHex(path[i+2]) {
			raw, escaped = append(raw, unhex(path[i+1])<<4|unhex(path[i+2])), append(escaped, true)
			i += 2

			continue
		}
		raw, escaped = append(raw, path[i]), append(escaped, false)
	}
	var b strings.Builder
	for i := 0; i < len(raw); {
		r, size := utf8.DecodeRune(raw[i:])
		keep := (r == utf8.RuneError && size == 1) || r == '%' || r == ' ' || !unicode.IsPrint(r) ||
			(escaped[i] && strings.ContainsRune(`/?#\`, r))
		for _, c := range raw[i : i+size] {
			if keep {
				writeEscaped(&b, c)
			} else {
				b.WriteByte(c)
			}
		}
		i += size
	}

	return b.String() + tail
}

// asciiURL is url with every byte a header or a feed may not carry raw
// percent-encoded; what is encoded already stays.
func asciiURL(url string) string {
	var b strings.Builder
	for i := 0; i < len(url); i++ {
		if c := url[i]; c <= ' ' || c >= 0x7f {
			writeEscaped(&b, c)
		} else {
			b.WriteByte(c)
		}
	}

	return b.String()
}

func writeEscaped(b *strings.Builder, c byte) {
	const digits = "0123456789ABCDEF"
	b.Write([]byte{'%', digits[c>>4], digits[c&15]})
}

func isHex(c byte) bool {
	return '0' <= c && c <= '9' || 'a' <= c && c <= 'f' || 'A' <= c && c <= 'F'
}

func unhex(c byte) byte {
	switch {
	case c <= '9':
		return c - '0'
	case c >= 'a':
		return c - 'a' + 10
	}

	return c - 'A' + 10
}

// decodeRedirectPaths rewrites the stored redirects to redirectFrom and
// redirectPath. Two of a
// locale that turn out to be one path become one: the row spelled as browsers
// send it (upper-case %XX) stays, being the one that answered until now. The
// others are deleted and logged.
func decodeRedirectPaths(ctx context.Context) error {
	if exists, err := schema.HasTable(ctx, tableRedirects); err != nil || !exists {
		return err
	}
	rows, err := db.Table(tableRedirects).OrderBy("id").Get[RedirectRow](ctx)
	if err != nil {
		return err
	}
	type key struct {
		locale, from string
	}
	groups := map[key][]RedirectRow{}
	var order []key
	for _, r := range rows {
		k := key{from: redirectFrom(r.FromPath)}
		if r.Locale != nil {
			k.locale = *r.Locale
		}
		if _, ok := groups[k]; !ok {
			order = append(order, k)
		}
		groups[k] = append(groups[k], r)
	}

	return db.Transaction(ctx, func(ctx context.Context) error {
		for _, k := range order {
			group := groups[k]
			win := max(0, slices.IndexFunc(group, func(r RedirectRow) bool { return r.FromPath == asciiURL(k.from) }))
			for i, r := range group {
				if i == win {
					continue
				}
				slog.WarnContext(ctx, "cms: a duplicate redirect is deleted: another one has the same path",
					"id", r.ID, "from_path", r.FromPath, "to_path", r.ToPath, "kept_id", group[win].ID, "kept_to_path", group[win].ToPath)
				if _, err := db.Table(tableRedirects).WhereEq("id", r.ID).Delete(ctx); err != nil {
					return err
				}
			}
			r := group[win]
			to := r.ToPath
			if !isExternal(to) {
				to = redirectPath(to)
			}
			if k.from == r.FromPath && to == r.ToPath {
				continue
			}
			if _, err := db.Table(tableRedirects).WhereEq("id", r.ID).
				Update(ctx, db.Values{"from_path": k.from, "to_path": to}); err != nil {
				return err
			}
		}

		return nil
	})
}
