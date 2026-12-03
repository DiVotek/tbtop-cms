// Package richtext renders the Lexical editor state the cms stores for rich text:
// to HTML for the site, to markdown for a page's markdown twin, and from HTML (a
// legacy value, or what the API takes) to editor nodes. A port of PHP
// RichtextHtmlRenderer, RichtextMarkdownRenderer and RichtextHtmlToNodes.
//
// Values are decoded JSON (map[string]any, []any, string, float64, bool, nil).
package richtext

import (
	"encoding/json"
	"strings"
	"unicode"
)

const (
	maxDepth = 64
	maxNodes = 10_000
)

// ToHTML is the HTML of a stored richtext value: an editor state ({root}), its
// JSON text or plain text (one paragraph); "" for anything else.
func ToHTML(value any) string {
	root, ok := Root(value)
	if !ok {
		return ""
	}
	r := &htmlRenderer{}

	return r.children(root, 0)
}

// ToMarkdown is the markdown of a stored richtext value; "" when there is
// nothing to render. Links keep their stored URLs; see [ToMarkdownAt].
func ToMarkdown(value any) string { return ToMarkdownAt(value, "") }

// ToMarkdownAt is [ToMarkdown] with every relative link made absolute against
// base, the site URL (mdtext.Absolute), as a page's markdown twin needs.
func ToMarkdownAt(value any, base string) string {
	root, ok := Root(value)
	if !ok {
		return ""
	}
	m := &markdownRenderer{base: base}

	return strings.TrimSpace(m.blocks(root, 0))
}

// Root is the editor state's root node of a stored value.
func Root(value any) (map[string]any, bool) {
	switch v := value.(type) {
	case map[string]any:
		root, ok := v["root"].(map[string]any)

		return root, ok
	case string:
		var state any
		if err := json.Unmarshal([]byte(v), &state); err == nil {
			if m, ok := state.(map[string]any); ok {
				root, ok := m["root"].(map[string]any)

				return root, ok
			}
		}
		if strings.TrimSpace(v) == "" {
			return nil, false
		}
		if LooksLikeHTML(v) {
			root, ok := FromHTML(v)["root"].(map[string]any)

			return root, ok
		}
		paragraph := map[string]any{"type": "paragraph", "children": []any{
			map[string]any{"type": "text", "text": v, "format": float64(0)},
		}}

		return map[string]any{"children": []any{paragraph}}, true
	}

	return nil, false
}

// LooksLikeHTML is "<tag" at the start, as PHP RichtextState::isHtml.
func LooksLikeHTML(text string) bool {
	rest, ok := strings.CutPrefix(strings.TrimLeftFunc(text, unicode.IsSpace), "<")
	if !ok {
		return false
	}
	n := 0
	for n < len(rest) && isASCIIAlnum(rest[n]) {
		n++
	}
	if n == 0 || !isASCIIAlpha(rest[0]) || n == len(rest) {
		return false
	}
	next := rune(rest[n])

	return unicode.IsSpace(next) || next == '/' || next == '>'
}

// SafeURL reports whether a link may point at url: relative URLs and
// http(s), mailto and tel.
func SafeURL(url string) bool {
	url = strings.Map(func(r rune) rune {
		if r == '\t' || r == '\r' || r == '\n' {
			return -1
		}

		return r
	}, url)
	url = strings.TrimFunc(url, func(r rune) bool { return r <= ' ' })
	if url == "" {
		return false
	}
	if c := url[0]; c == '/' || c == '#' || c == '?' {
		return true
	}
	scheme, _, found := strings.Cut(url, ":")
	if !found {
		return true
	}
	isScheme := scheme != "" && isASCIIAlpha(scheme[0])
	for i := 0; isScheme && i < len(scheme); i++ {
		c := scheme[i]
		isScheme = isASCIIAlnum(c) || c == '+' || c == '.' || c == '-'
	}
	if !isScheme {
		return true
	}
	switch strings.ToLower(scheme) {
	case "http", "https", "mailto", "tel":
		return true
	}

	return false
}

// Escape is PHP htmlspecialchars(.., ENT_QUOTES).
func Escape(text string) string {
	var b strings.Builder
	b.Grow(len(text))
	for _, c := range text {
		switch c {
		case '&':
			b.WriteString("&amp;")
		case '<':
			b.WriteString("&lt;")
		case '>':
			b.WriteString("&gt;")
		case '"':
			b.WriteString("&quot;")
		case '\'':
			b.WriteString("&#039;")
		default:
			b.WriteRune(c)
		}
	}

	return b.String()
}

func isASCIIAlpha(c byte) bool { return (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') }

func isASCIIAlnum(c byte) bool { return isASCIIAlpha(c) || (c >= '0' && c <= '9') }

// nodeList is the object children of node.
func nodeList(node map[string]any) []map[string]any {
	list, _ := node["children"].([]any)
	out := make([]map[string]any, 0, len(list))
	for _, item := range list {
		if m, ok := item.(map[string]any); ok {
			out = append(out, m)
		}
	}

	return out
}

func str(node map[string]any, key string) string {
	s, _ := node[key].(string)

	return s
}

func intOf(node map[string]any, key string) (int64, bool) {
	f, ok := node[key].(float64)
	if !ok || f != float64(int64(f)) {
		if i, ok := node[key].(int); ok {
			return int64(i), true
		}

		return 0, false
	}

	return int64(f), true
}
