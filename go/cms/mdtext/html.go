package mdtext

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	"golang.org/x/net/html"
)

// Raw is an element whose data-md attribute is markdown already: a component
// that writes its own puts it there.
const Raw = "tbtop-md"

var (
	// htmlDropped have no text for a reader of markdown. nav is a page's
	// contents and breadcrumbs, which markdown shows by its headings.
	htmlDropped = []string{"script", "style", "template", "noscript", "svg", "canvas", "iframe", "object", "video", "audio",
		"input", "select", "textarea", "nav", "link", "meta"}
	htmlBlocks = []string{Raw, "address", "article", "aside", "blockquote", "details", "dialog", "div", "dl", "dt", "dd", "fieldset", "figcaption",
		"figure", "footer", "form", "h1", "h2", "h3", "h4", "h5", "h6", "header", "hr", "li", "main", "ol", "p", "pre", "section", "summary", "table", "ul"}
)

// FromHTML is a rendered page's HTML as markdown: headings, paragraphs,
// lists, tables, links and pictures; layout, controls and what the page hides
// from screen readers (aria-hidden) are left out. Relative URLs are made
// absolute against base; safe reports whether one may be linked.
func FromHTML(source, base string, safe func(string) bool) string {
	doc, err := html.Parse(strings.NewReader(source))
	if err != nil {
		return ""
	}
	w := &htmlWriter{base: base, safe: safe}

	return strings.Join(w.blocks(doc), "\n\n")
}

type htmlWriter struct {
	base string
	safe func(string) bool
	// card is the link around blocks (a card): its heading takes it.
	card string
}

func htmlAttr(n *html.Node, name string) (string, bool) {
	for _, a := range n.Attr {
		if a.Key == name {
			return a.Val, true
		}
	}

	return "", false
}

func htmlSkips(n *html.Node) bool {
	if n.Type != html.ElementNode {
		return n.Type != html.TextNode && n.Type != html.DocumentNode
	}
	if hidden, _ := htmlAttr(n, "aria-hidden"); hidden == "true" || slices.Contains(htmlDropped, n.Data) {
		return true
	}
	if n.Data != "button" {
		return false
	}
	// A button that folds text out is that text's title; another is a control.
	_, folds := htmlAttr(n, "aria-expanded")

	return !folds
}

func htmlHasBlock(n *html.Node) bool {
	for c := range n.ChildNodes() {
		if !htmlSkips(c) && c.Type == html.ElementNode && (slices.Contains(htmlBlocks, c.Data) || htmlHasBlock(c)) {
			return true
		}
	}

	return false
}

// blocks are the children of n as markdown blocks.
func (w *htmlWriter) blocks(n *html.Node) []string {
	var out []string
	var run strings.Builder
	flush := func() {
		if text := tidyInline(run.String()); text != "" {
			out = append(out, EscapeLineStart(text))
		}
		run.Reset()
	}
	var last *html.Node
	for c := range n.ChildNodes() {
		if htmlSkips(c) {
			continue
		}
		if c.Type == html.TextNode || !slices.Contains(htmlBlocks, c.Data) && !htmlHasBlock(c) {
			w.join(&run, last, c)
			last = c

			continue
		}
		flush()
		last = nil
		out = append(out, w.block(c)...)
	}
	flush()

	return out
}

func (w *htmlWriter) block(n *html.Node) []string {
	one := func(s string) []string {
		if strings.TrimSpace(s) == "" {
			return nil
		}

		return []string{s}
	}
	switch n.Data {
	case Raw:
		md, _ := htmlAttr(n, "data-md")

		return one(strings.TrimSpace(md))
	case "h1", "h2", "h3", "h4", "h5", "h6":
		text := tidyInline(w.inline(n))
		if text != "" && w.card != "" {
			text = "[" + text + "](" + w.card + ")"
			w.card = ""
		}
		if text == "" {
			return nil
		}

		return one(strings.Repeat("#", int(n.Data[1]-'0')) + " " + strings.ReplaceAll(text, "  \n", " "))
	case "hr":
		return one("---")
	case "ul", "ol":
		return one(w.list(n))
	case "table":
		return one(w.table(n))
	case "pre":
		return one(Fence(htmlText(n), ""))
	case "blockquote":
		return one(prefixLines(strings.Join(w.blocks(n), "\n\n"), "> ", "> "))
	case "dt":
		if text := tidyInline(w.inline(n)); text != "" {
			return one("**" + text + "**")
		}

		return nil
	case "a":
		href, ok := w.href(n)
		if !ok {
			return w.blocks(n)
		}
		before := w.card
		w.card = href
		out := w.blocks(n)
		switch {
		case w.card == "" || len(out) == 0:
		case len(out) == 1 && !strings.ContainsAny(out[0], "[\n"):
			out[0] = "[" + out[0] + "](" + w.card + ")"
		default:
			out = append(out, "<"+w.card+">")
		}
		w.card = before

		return out
	}

	return w.blocks(n)
}

// join writes c after last. Two elements with nothing between them are parts
// the layout sets apart (a flex row of spans), so a space goes in.
func (w *htmlWriter) join(b *strings.Builder, last, c *html.Node) {
	text := w.inlineNode(c)
	if last != nil && last.Type == html.ElementNode && c.Type == html.ElementNode && text != "" {
		b.WriteByte(' ')
	}
	b.WriteString(text)
}

func (w *htmlWriter) inline(n *html.Node) string {
	var b strings.Builder
	var last *html.Node
	for c := range n.ChildNodes() {
		if !htmlSkips(c) {
			w.join(&b, last, c)
			last = c
		}
	}

	return b.String()
}

func (w *htmlWriter) inlineNode(n *html.Node) string {
	if n.Type == html.TextNode {
		return Escape(strings.Map(func(r rune) rune {
			if r == '\n' || r == '\r' || r == '\t' {
				return ' '
			}

			return r
		}, n.Data))
	}
	switch n.Data {
	case Raw:
		md, _ := htmlAttr(n, "data-md")

		return Inline(md)
	case "br":
		return "\n"
	case "strong", "b":
		return wrapInline(w.inline(n), "**")
	case "em", "i":
		return wrapInline(w.inline(n), "*")
	case "code", "kbd":
		text := Inline(htmlText(n))
		if text == "" {
			return ""
		}
		ticks := strings.Repeat("`", LongestRun(text, '`')+1)
		if len(ticks) > 1 {
			text = " " + text + " "
		}

		return ticks + text + ticks
	case "img":
		alt, _ := htmlAttr(n, "alt")
		src, _ := htmlAttr(n, "src")
		// A picture without alt is decoration.
		if alt = Inline(alt); alt == "" || src == "" || !w.safe(src) {
			return ""
		}

		return "![" + Escape(alt) + "](" + URL(Absolute(src, w.base)) + ")"
	case "a":
		text := tidyInline(w.inline(n))
		href, ok := w.href(n)
		if !ok || text == "" {
			return text
		}

		return "[" + text + "](" + href + ")"
	}

	return w.inline(n)
}

// href is the link's absolute URL; false for a place on the same page.
func (w *htmlWriter) href(n *html.Node) (string, bool) {
	href, _ := htmlAttr(n, "href")
	if href = strings.TrimSpace(href); href == "" || href[0] == '#' || !w.safe(href) {
		return "", false
	}

	return URL(Absolute(href, w.base)), true
}

func (w *htmlWriter) list(n *html.Node) string {
	number := 1
	if s, ok := htmlAttr(n, "start"); ok {
		if v, err := strconv.Atoi(s); err == nil {
			number = v
		}
	}
	var items []string
	isLoose := false
	for c := range n.ChildNodes() {
		if htmlSkips(c) || c.Type != html.ElementNode {
			continue
		}
		parts := w.blocks(c)
		if len(parts) == 0 {
			continue
		}
		mark := "- "
		if n.Data == "ol" {
			mark = fmt.Sprintf("%d. ", number)
			number++
		}
		body := parts[0]
		for i, p := range parts[1:] {
			// A nested list stays tight under its item's line.
			if i == 0 && (strings.HasPrefix(p, "- ") || strings.HasPrefix(p, "1. ")) {
				body += "\n" + p
			} else {
				body, isLoose = body+"\n\n"+p, true
			}
		}
		items = append(items, prefixLines(body, mark, strings.Repeat(" ", len(mark))))
	}
	if isLoose {
		return strings.Join(items, "\n\n")
	}

	return strings.Join(items, "\n")
}

func (w *htmlWriter) table(n *html.Node) string {
	var rows [][]string
	width := 0
	var walk func(n *html.Node)
	walk = func(n *html.Node) {
		for c := range n.ChildNodes() {
			if htmlSkips(c) || c.Type != html.ElementNode {
				continue
			}
			if c.Data != "tr" {
				walk(c)

				continue
			}
			var row []string
			for cell := range c.ChildNodes() {
				if cell.Type == html.ElementNode && (cell.Data == "td" || cell.Data == "th") {
					row = append(row, Inline(strings.Join(w.blocks(cell), " ")))
				}
			}
			rows, width = append(rows, row), max(width, len(row))
		}
	}
	walk(n)
	if width == 0 {
		return ""
	}
	var lines []string
	for i, row := range rows {
		for len(row) < width {
			row = append(row, "")
		}
		lines = append(lines, "| "+strings.Join(row, " | ")+" |")
		if i == 0 {
			lines = append(lines, "|"+strings.Repeat(" --- |", width))
		}
	}

	return strings.Join(lines, "\n")
}

func htmlText(n *html.Node) string {
	if n.Type == html.TextNode {
		return n.Data
	}
	var b strings.Builder
	for c := range n.ChildNodes() {
		b.WriteString(htmlText(c))
	}

	return b.String()
}

// tidyInline collapses whitespace; a line break (<br>) becomes a hard one.
func tidyInline(text string) string {
	var lines []string
	for _, line := range strings.Split(text, "\n") {
		if line = Inline(line); line != "" {
			lines = append(lines, line)
		}
	}

	return strings.Join(lines, "  \n")
}

// wrapInline keeps the spaces around marked text outside the marks, where
// markdown wants them.
func wrapInline(text, mark string) string {
	trimmed := strings.TrimSpace(text)
	if trimmed == "" {
		return text
	}
	start := strings.Index(text, trimmed)

	return text[:start] + mark + trimmed + mark + text[start+len(trimmed):]
}

func prefixLines(text, first, rest string) string {
	lines := strings.Split(text, "\n")
	for i, line := range lines {
		switch {
		case i == 0:
			lines[i] = first + line
		case line != "" || strings.TrimSpace(rest) != "":
			lines[i] = strings.TrimRight(rest+line, " ")
			if strings.HasSuffix(line, "  ") {
				lines[i] += "  "
			}
		}
	}

	return strings.Join(lines, "\n")
}
