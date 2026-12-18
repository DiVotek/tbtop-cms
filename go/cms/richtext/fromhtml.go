package richtext

import (
	"slices"
	"strconv"
	"strings"

	"golang.org/x/net/html"
)

var dropped = []string{
	"script", "style", "template", "iframe", "noscript", "object", "embed", "svg", "math", "head", "title",
	"textarea", "select", "canvas", "frame", "frameset",
}

// containers are block containers with no node of their own: their inline
// content becomes paragraphs.
var containers = []string{
	"div", "section", "article", "header", "footer", "main", "aside", "nav", "figure", "figcaption", "address",
	"details", "summary", "form", "fieldset", "table", "caption", "tr", "td", "th", "dl", "dt", "dd",
}

var blockTypes = []string{"paragraph", "heading", "quote", "list", "listitem", "code", "image"}

func formatBit(tag string) int64 {
	switch tag {
	case "strong", "b":
		return 1
	case "em", "i":
		return 2
	case "s":
		return 4
	case "u":
		return 8
	case "code":
		return 16
	}

	return 0
}

// Fragment is a parsed HTML fragment: the body's nodes, and whether head
// elements (<title>, <meta>, <style>, ...) came before them.
type Fragment struct {
	Body    []*html.Node
	HasHead bool
}

// Parse parses an HTML fragment as a browser does: head
// elements before any content are set aside.
func Parse(source string) Fragment {
	doc, err := html.Parse(strings.NewReader(source))
	if err != nil {
		return Fragment{}
	}
	var frag Fragment
	for n := range doc.Descendants() {
		if n.Type != html.ElementNode {
			continue
		}
		switch n.Data {
		case "head":
			frag.HasHead = n.FirstChild != nil
		case "body":
			for c := n.FirstChild; c != nil; c = c.NextSibling {
				frag.Body = append(frag.Body, c)
			}

			return frag
		}
	}

	return frag
}

// FromHTML is the editor state ({root: {children}}) of an HTML fragment, as the
// admin editor reads pasted HTML. No markup passes through; only a link's href
// is kept, and an img with data-media-id (a media library id) becomes a
// picture node at the top level with its alt; any other img is dropped.
// Every node carries the fields Lexical's own JSON has (type root, version,
// format, indent, ...), so the admin editor opens the state as it is stored.
func FromHTML(source string) map[string]any {
	c := &converter{}
	children := c.children(Parse(source).Body, 0, 0)
	root := map[string]any{"type": "root", "children": wrapInline(children, "paragraph")}
	serialize(root)

	return map[string]any{"root": root}
}

// serialize fills in the fields Lexical's parseEditorState needs and its
// exportJSON writes: without them the editor refuses the state.
func serialize(node map[string]any) {
	node["version"] = float64(1)
	switch str(node, "type") {
	case "text":
		node["detail"], node["mode"], node["style"] = float64(0), "normal", ""
		if _, ok := node["format"]; !ok {
			node["format"] = float64(0)
		}

		return
	case "linebreak", "image":
		return
	case "paragraph":
		node["textFormat"], node["textStyle"] = float64(0), ""
	case "list":
		node["start"], node["tag"] = float64(1), "ul"
		if str(node, "listType") == "number" {
			node["tag"] = "ol"
		}
	case "link":
		node["rel"], node["target"], node["title"] = nil, nil, nil
	}
	node["direction"], node["format"], node["indent"] = "ltr", "", float64(0)
	kids, _ := node["children"].([]any)
	for i, kid := range kids {
		child, ok := kid.(map[string]any)
		if !ok {
			continue
		}
		if str(child, "type") == "listitem" {
			child["value"] = float64(i + 1)
		}
		serialize(child)
	}
}

type converter struct {
	nodes int
}

// children: depth counts output nesting (blocks, links) only.
func (c *converter) children(nodes []*html.Node, format int64, depth int) []any {
	if depth >= maxDepth {
		return []any{}
	}
	out := []any{}
	for _, node := range nodes {
		if c.nodes >= maxNodes {
			break
		}
		c.nodes++
		out = append(out, c.node(node, format, depth)...)
	}

	return out
}

func childNodes(n *html.Node) []*html.Node {
	var out []*html.Node
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		out = append(out, c)
	}

	return out
}

func (c *converter) node(node *html.Node, format int64, depth int) []any {
	switch node.Type {
	case html.TextNode:
		if node.Data == "" {
			return nil
		}

		return []any{map[string]any{"type": "text", "text": node.Data, "format": float64(format)}}
	case html.ElementNode:
	default:
		return nil
	}
	tag := node.Data
	kids := childNodes(node)
	if slices.Contains(dropped, tag) {
		return nil
	}
	if bit := formatBit(tag); bit != 0 {
		return c.children(kids, format|bit, depth)
	}
	switch tag {
	case "p":
		inner := c.children(kids, format, depth+1)
		if slices.ContainsFunc(inner, isImage) {
			return wrapInline(inner, "paragraph")
		}

		return []any{map[string]any{"type": "paragraph", "children": inner}}
	case "img":
		return imageFromHTML(node)
	case "h1", "h2", "h3", "h4", "h5", "h6":
		heading := c.block("heading", kids, format, depth)
		heading["tag"] = tag

		return []any{heading}
	case "blockquote":
		return []any{c.block("quote", kids, format, depth)}
	case "ul", "ol":
		items := c.children(kids, format, depth+1)
		listType := "bullet"
		if tag == "ol" {
			listType = "number"
		}

		return []any{map[string]any{"type": "list", "listType": listType, "children": wrapInline(items, "listitem")}}
	case "li":
		return []any{c.block("listitem", kids, format, depth)}
	case "pre":
		return []any{map[string]any{"type": "code", "children": []any{
			map[string]any{"type": "text", "text": textContent(kids), "format": float64(0)},
		}}}
	case "br":
		return []any{map[string]any{"type": "linebreak"}}
	case "a":
		inner := c.children(kids, format, depth+1)
		href := attr(node, "href")
		switch {
		case href == "":
			return inner
		case slices.ContainsFunc(inner, isBlock):
			return linkAround(inner, href)
		}

		return []any{map[string]any{"type": "link", "url": href, "children": inner}}
	}
	if slices.Contains(containers, tag) {
		return wrapInline(c.children(kids, format, depth), "paragraph")
	}

	return c.children(kids, format, depth)
}

// block: a picture lives only at the top level, so one inside is dropped.
func (c *converter) block(kind string, kids []*html.Node, format int64, depth int) map[string]any {
	children := slices.DeleteFunc(c.children(kids, format, depth+1), isImage)

	return map[string]any{"type": kind, "children": children}
}

// imageFromHTML is the picture node of an img naming its media item.
func imageFromHTML(node *html.Node) []any {
	id, err := strconv.ParseInt(strings.TrimSpace(attr(node, "data-media-id")), 10, 64)
	if err != nil || id < 1 {
		return nil
	}

	return []any{map[string]any{
		"type": "image", "version": float64(1), "mediaId": float64(id),
		"src": attr(node, "src"), "alt": strings.TrimSpace(attr(node, "alt")),
	}}
}

func isImage(node any) bool {
	m, ok := node.(map[string]any)

	return ok && str(m, "type") == "image"
}

func attr(n *html.Node, name string) string {
	for _, a := range n.Attr {
		if a.Key == name {
			return a.Val
		}
	}

	return ""
}

// TextContent is the text of nodes, tags dropped.
func textContent(nodes []*html.Node) string {
	var b strings.Builder
	for _, n := range nodes {
		if n.Type == html.TextNode {
			b.WriteString(n.Data)
		} else {
			b.WriteString(textContent(childNodes(n)))
		}
	}

	return b.String()
}

func isBlock(node any) bool {
	m, ok := node.(map[string]any)

	return ok && slices.Contains(blockTypes, str(m, "type"))
}

// linkAround hoists a block out of a link and moves the link inside it.
func linkAround(nodes []any, href string) []any {
	return groupRuns(nodes,
		func(run []any) any { return map[string]any{"type": "link", "url": href, "children": run} },
		func(block map[string]any) any {
			if str(block, "type") == "image" {
				return block
			}
			kids, _ := block["children"].([]any)
			block["children"] = linkAround(kids, href)

			return block
		})
}

// wrapInline wraps each run of loose inline nodes in a wrapper node;
// whitespace-only runs are dropped.
func wrapInline(nodes []any, wrapper string) []any {
	return groupRuns(nodes, func(run []any) any { return map[string]any{"type": wrapper, "children": run} }, nil)
}

func groupRuns(nodes []any, wrapRun func([]any) any, mapBlock func(map[string]any) any) []any {
	out := []any{}
	var run []any
	flush := func() {
		if !isBlankRun(run) {
			out = append(out, wrapRun(run))
		}
		run = nil
	}
	for _, node := range nodes {
		if !isBlock(node) {
			run = append(run, node)

			continue
		}
		flush()
		if mapBlock != nil {
			out = append(out, mapBlock(node.(map[string]any)))
		} else {
			out = append(out, node)
		}
	}
	flush()

	return out
}

func isBlankRun(run []any) bool {
	for _, node := range run {
		m, _ := node.(map[string]any)
		if str(m, "type") != "text" || strings.TrimSpace(str(m, "text")) != "" {
			return false
		}
	}

	return true
}

// Repair completes, anywhere in value (a decoded JSON column), each editor
// state whose root has no type: [FromHTML] wrote those before it filled in
// Lexical's fields, and the admin editor refuses them. It reports whether it
// changed anything.
func Repair(value any) bool {
	changed := false
	switch v := value.(type) {
	case map[string]any:
		if root, ok := v["root"].(map[string]any); ok && root["type"] == nil {
			if _, ok := root["children"].([]any); ok {
				root["type"] = "root"
				serialize(root)
				changed = true
			}
		}
		for _, child := range v {
			changed = Repair(child) || changed
		}
	case []any:
		for _, child := range v {
			changed = Repair(child) || changed
		}
	}

	return changed
}
