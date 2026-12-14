package richtext

import (
	"strconv"
	"strings"

	"github.com/DiVotek/tbtop-cms/go/cms/mdtext"
)

// markdownRenderer turns Lexical nodes into markdown for a page's markdown
// twin.
type markdownRenderer struct {
	nodes int
	// base makes relative links absolute; "" keeps them.
	base string
	// images finds the pictures' media items; nil drops them.
	images Images
}

// mdFormats are the format bits and their markers; code (16) wraps alone.
var mdFormats = [...]struct {
	bit    int64
	marker string
}{{1, "**"}, {2, "_"}, {4, "~~"}}

const formatCode = 16

func (m *markdownRenderer) blocks(node map[string]any, depth int) string {
	var parts []string
	for _, child := range m.children(node, depth) {
		if part := m.block(child, depth+1); strings.TrimSpace(part) != "" {
			parts = append(parts, part)
		}
	}

	return strings.Join(parts, "\n\n")
}

func (m *markdownRenderer) block(node map[string]any, depth int) string {
	switch str(node, "type") {
	case "paragraph":
		return mdtext.EscapeLineStart(m.inline(node, depth))
	case "heading":
		return m.heading(node, depth)
	case "quote":
		return quote(m.inline(node, depth))
	case "list":
		return m.list(node, depth, 0)
	case "code":
		return m.code(node, depth)
	case "image":
		return markdownImage(node, m.base, m.images)
	}

	return m.node(node, depth)
}

// heading: the page heading is the only H1, so h1 becomes ##.
func (m *markdownRenderer) heading(node map[string]any, depth int) string {
	level := 0
	if n, err := strconv.Atoi(strings.TrimPrefix(str(node, "tag"), "h")); err == nil && strings.HasPrefix(str(node, "tag"), "h") && n >= 1 && n <= 6 {
		level = max(n, 2)
	}
	text := mdtext.Inline(m.inline(node, depth))
	switch {
	case text == "":
		return ""
	case level == 0:
		return mdtext.EscapeLineStart(text)
	}

	return strings.Repeat("#", level) + " " + text
}

func (m *markdownRenderer) list(node map[string]any, depth, indent int) string {
	ordered := str(node, "listType") == "number"
	number := int64(1)
	if n, ok := intOf(node, "start"); ok && n > 0 {
		number = n
	}
	step := 2
	if ordered {
		step = 3
	}
	pad := strings.Repeat(" ", indent)
	var lines []string
	for _, item := range m.children(node, depth) {
		text, nested := m.listItem(item, depth+1, indent+step)
		if text != "" {
			marker := "- "
			if ordered {
				marker = strconv.FormatInt(number, 10) + ". "
				number++
			}
			lines = append(lines, pad+marker+text)
		}
		lines = append(lines, nested...)
	}

	return strings.Join(lines, "\n")
}

func (m *markdownRenderer) listItem(item map[string]any, depth, indent int) (string, []string) {
	var text strings.Builder
	var nested []string
	for _, child := range m.children(item, depth) {
		if str(child, "type") == "list" {
			for _, line := range strings.Split(m.list(child, depth+1, indent), "\n") {
				if strings.TrimSpace(line) != "" {
					nested = append(nested, line)
				}
			}

			continue
		}
		text.WriteString(m.node(child, depth+1))
	}

	return mdtext.EscapeLineStart(mdtext.Inline(text.String())), nested
}

func (m *markdownRenderer) code(node map[string]any, depth int) string {
	var text strings.Builder
	for _, child := range m.children(node, depth) {
		if str(child, "type") == "linebreak" {
			text.WriteByte('\n')
		} else {
			text.WriteString(str(child, "text"))
		}
	}

	return mdtext.Fence(text.String(), "")
}

func (m *markdownRenderer) inline(node map[string]any, depth int) string {
	var b strings.Builder
	for _, child := range m.children(node, depth) {
		b.WriteString(m.node(child, depth+1))
	}

	return b.String()
}

func (m *markdownRenderer) node(node map[string]any, depth int) string {
	switch str(node, "type") {
	case "text":
		return mdTextNode(node)
	case "linebreak":
		return "  \n"
	case "link", "autolink":
		return m.link(node, m.inline(node, depth))
	}

	return m.inline(node, depth)
}

func (m *markdownRenderer) children(node map[string]any, depth int) []map[string]any {
	if depth >= maxDepth {
		return nil
	}
	var out []map[string]any
	for _, child := range nodeList(node) {
		if m.nodes >= maxNodes {
			break
		}
		m.nodes++
		out = append(out, child)
	}

	return out
}

// mdTextNode: markers hug the words, "** bold **" is not bold in markdown.
func mdTextNode(node map[string]any) string {
	text := str(node, "text")
	format, _ := intOf(node, "format")
	if strings.TrimSpace(text) == "" {
		return text
	}
	if format&formatCode != 0 {
		return codeSpan(text)
	}
	trimmedStart := strings.TrimLeft(text, " \t\n\r\v\f")
	lead := text[:len(text)-len(trimmedStart)]
	inner := strings.TrimRight(trimmedStart, " \t\n\r\v\f")
	trail := trimmedStart[len(inner):]
	inner = mdtext.Escape(inner)
	for _, f := range mdFormats {
		if format&f.bit != 0 {
			inner = f.marker + inner + f.marker
		}
	}

	return lead + inner + trail
}

func (m *markdownRenderer) link(node map[string]any, text string) string {
	url := strings.TrimSpace(str(node, "url"))
	if url == "" || !SafeURL(url) || strings.TrimSpace(text) == "" {
		return text
	}

	return "[" + text + "](" + mdtext.URL(mdtext.Absolute(url, m.base)) + ")"
}

func quote(markdown string) string {
	markdown = strings.TrimSpace(markdown)
	if markdown == "" {
		return ""
	}
	lines := strings.Split(markdown, "\n")
	for i, line := range lines {
		lines[i] = "> " + line
	}

	return strings.Join(lines, "\n")
}

func codeSpan(text string) string {
	ticks := strings.Repeat("`", mdtext.LongestRun(text, '`')+1)
	pad := ""
	if strings.HasPrefix(text, "`") || strings.HasSuffix(text, "`") {
		pad = " "
	}

	return ticks + pad + text + pad + ticks
}
