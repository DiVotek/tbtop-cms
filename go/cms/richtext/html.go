package richtext

import (
	"fmt"
	"strings"
)

// Text format bits and their tags, innermost first.
var htmlFormats = []struct {
	bit int64
	tag string
}{{1, "strong"}, {2, "em"}, {16, "code"}, {8, "u"}, {4, "s"}, {32, "sub"}, {64, "sup"}}

type htmlRenderer struct {
	nodes  int
	images Images
}

func (r *htmlRenderer) children(node map[string]any, depth int) string {
	if depth >= maxDepth {
		return ""
	}
	var b strings.Builder
	for _, child := range nodeList(node) {
		if r.nodes >= maxNodes {
			break
		}
		r.nodes++
		b.WriteString(r.node(child, depth+1))
	}

	return b.String()
}

func (r *htmlRenderer) node(node map[string]any, depth int) string {
	switch str(node, "type") {
	case "paragraph":
		return r.block("p", node, depth)
	case "heading":
		tag := str(node, "tag")
		switch tag {
		case "h1", "h2", "h3", "h4", "h5", "h6":
		default:
			tag = "p"
		}

		return r.block(tag, node, depth)
	case "quote":
		return r.block("blockquote", node, depth)
	case "list":
		return r.list(node, depth)
	case "listitem":
		return r.block("li", node, depth)
	case "code":
		return "<pre><code>" + r.children(node, depth) + "</code></pre>"
	case "linebreak":
		return "<br>"
	case "text":
		return htmlText(node)
	case "link", "autolink":
		return htmlLink(node, r.children(node, depth))
	case "image":
		return htmlImage(node, r.images)
	}

	return r.children(node, depth)
}

func (r *htmlRenderer) block(tag string, node map[string]any, depth int) string {
	align := ""
	switch a := str(node, "format"); a {
	case "center", "right", "justify":
		align = fmt.Sprintf(` style="text-align:%s"`, a)
	}

	return "<" + tag + align + ">" + r.children(node, depth) + "</" + tag + ">"
}

func (r *htmlRenderer) list(node map[string]any, depth int) string {
	ordered := str(node, "listType") == "number"
	tag := "ul"
	if ordered {
		tag = "ol"
	}
	start := ""
	if s, ok := intOf(node, "start"); ok && ordered && s > 1 {
		start = fmt.Sprintf(` start="%d"`, s)
	}

	return "<" + tag + start + ">" + r.children(node, depth) + "</" + tag + ">"
}

func htmlText(node map[string]any) string {
	format, _ := intOf(node, "format")
	html := Escape(str(node, "text"))
	for _, f := range htmlFormats {
		if format&f.bit != 0 {
			html = "<" + f.tag + ">" + html + "</" + f.tag + ">"
		}
	}

	return html
}

func htmlLink(node map[string]any, children string) string {
	url := str(node, "url")
	if !SafeURL(url) {
		return children
	}
	attrs := `href="` + Escape(url) + `"`
	if title := str(node, "title"); title != "" {
		attrs += ` title="` + Escape(title) + `"`
	}
	switch target := str(node, "target"); target {
	case "_blank":
		attrs += ` target="_blank" rel="noopener noreferrer"`
	case "_self":
		attrs += ` target="_self"`
	}

	return "<a " + attrs + ">" + children + "</a>"
}
