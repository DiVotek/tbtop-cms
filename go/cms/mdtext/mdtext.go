// Package mdtext holds the markdown text helpers the cms uses for markdown
// twins and llms.txt. A port of PHP Markdown and LlmsTxtMarkdown.
package mdtext

import (
	"strings"
)

// Escape backslash-escapes the characters that would turn text into markup.
func Escape(text string) string {
	var b strings.Builder
	b.Grow(len(text))
	for _, c := range text {
		switch c {
		case '\\', '`', '*', '_', '[', ']', '<', '>', '~', '|':
			b.WriteByte('\\')
		}
		b.WriteRune(c)
	}

	return b.String()
}

// EscapeLineStart escapes what reads as a heading, quote, list item or rule at a line start.
func EscapeLineStart(text string) string {
	lines := strings.Split(text, "\n")
	for i, line := range lines {
		body := strings.TrimLeft(line, " \t")
		indent := line[:len(line)-len(body)]
		if body != "" && strings.ContainsRune("#>+-=", rune(body[0])) {
			lines[i] = indent + "\\" + body

			continue
		}
		digits := 0
		for digits < len(body) && body[digits] >= '0' && body[digits] <= '9' {
			digits++
		}
		if digits > 0 && digits < len(body) && (body[digits] == '.' || body[digits] == ')') {
			lines[i] = indent + body[:digits] + "\\" + body[digits:]
		}
	}

	return strings.Join(lines, "\n")
}

// Inline collapses whitespace runs to one space and trims.
func Inline(text string) string {
	return strings.Join(strings.Fields(text), " ")
}

// Text is plain text as paragraphs: lines keep a hard break, everything is escaped.
func Text(text string) string {
	normalized := strings.ReplaceAll(text, "\r\n", "\n")
	var out []string
	for _, paragraph := range splitParagraphs(strings.TrimSpace(normalized)) {
		var lines []string
		for _, line := range strings.Split(strings.TrimSpace(paragraph), "\n") {
			if line = Escape(strings.TrimSpace(line)); line != "" {
				lines = append(lines, line)
			}
		}
		if joined := EscapeLineStart(strings.Join(lines, "  \n")); joined != "" {
			out = append(out, joined)
		}
	}

	return strings.Join(out, "\n\n")
}

func splitParagraphs(text string) []string {
	paragraphs := []string{""}
	blankRun := false
	for _, line := range strings.Split(text, "\n") {
		if strings.TrimSpace(line) == "" {
			blankRun = true

			continue
		}
		last := len(paragraphs) - 1
		switch {
		case blankRun && paragraphs[last] != "":
			paragraphs = append(paragraphs, line)
		case paragraphs[last] != "":
			paragraphs[last] += "\n" + line
		default:
			paragraphs[last] = line
		}
		blankRun = false
	}

	return paragraphs
}

// Heading is "## text"; "" for blank text.
func Heading(level int, text string) string {
	text = Inline(text)
	if text == "" {
		return ""
	}
	level = max(1, min(level, 6))

	return strings.Repeat("#", level) + " " + Escape(text)
}

// Link is "[text](url)"; an unsafe URL keeps only the text. safe reports
// whether url may be linked (richtext.SafeURL).
func Link(text, url string, safe func(string) bool) string {
	if !safe(url) {
		return Escape(Inline(text))
	}

	return "[" + Escape(Inline(text)) + "](" + URL(url) + ")"
}

// List is "- item" lines, blank items left out.
func List(items []string) string {
	var lines []string
	for _, item := range items {
		if item = Inline(item); item != "" {
			lines = append(lines, "- "+item)
		}
	}

	return strings.Join(lines, "\n")
}

// Fence is a fenced code block, the fence longer than any backtick run inside.
func Fence(text, info string) string {
	fence := strings.Repeat("`", max(LongestRun(text, '`')+1, 3))

	return fence + info + "\n" + strings.TrimRight(text, "\n") + "\n" + fence
}

// URL encodes the characters that end a markdown link destination.
func URL(url string) string {
	r := strings.NewReplacer(" ", "%20", "(", "%28", ")", "%29", "<", "%3C", ">", "%3E",
		"\t", "%09", "\n", "%0A", "\r", "%0D")

	return r.Replace(strings.TrimSpace(url))
}

// LinkText is link text for llms.txt: inline, with `\`, `[` and `]` escaped.
func LinkText(text string) string {
	r := strings.NewReplacer(`\`, `\\`, "[", `\[`, "]", `\]`)

	return r.Replace(Inline(text))
}

// Block is an editor's free text as a block: no headings or setext rules, at
// most one blank line.
func Block(text string) string {
	lines := strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n")
	for i, line := range lines {
		body := strings.TrimLeft(line, " \t")
		hashes := 0
		for hashes < len(body) && body[hashes] == '#' {
			hashes++
		}
		if hashes >= 1 && hashes <= 6 && hashes < len(body) && (body[hashes] == ' ' || body[hashes] == '\t') {
			lines[i] = strings.TrimLeft(body[hashes:], " \t")

			continue
		}
		rule := strings.TrimRight(body, " \t")
		if rule != "" && (strings.Trim(rule, "=") == "" || strings.Trim(rule, "-") == "") {
			lines[i] = ""
		}
	}
	out := strings.Join(lines, "\n")
	for strings.Contains(out, "\n\n\n") {
		out = strings.ReplaceAll(out, "\n\n\n", "\n\n")
	}

	return strings.TrimSpace(out)
}

// LongestRun is the longest run of c in text.
func LongestRun(text string, c byte) int {
	longest, run := 0, 0
	for i := 0; i < len(text); i++ {
		if text[i] == c {
			run++
			longest = max(longest, run)
		} else {
			run = 0
		}
	}

	return longest
}
