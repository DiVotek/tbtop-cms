package cms

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
)

// siteEdits applies [{old, new}] to source in order, each to what the one
// before left. old must be there exactly once: a guess would change the wrong
// place without a word.
func siteEdits(path, source string, list []any) (string, []string) {
	var errs []string
	for i, item := range list {
		edit, _ := item.(map[string]any)
		old, _ := edit["old"].(string)
		replacement, isText := edit["new"].(string)
		at := fmt.Sprintf("%s: edits[%d]", path, i)
		switch n := strings.Count(source, old); {
		case old == "" || !isText:
			errs = append(errs, at+" needs old, not empty, and new")
		case n == 0:
			errs = append(errs, at+".old is not in the file: copy it exactly, spaces and line breaks too")
		case n > 1:
			errs = append(errs, fmt.Sprintf("%s.old is there %d times: add the text around it", at, n))
		default:
			source = strings.Replace(source, old, replacement, 1)
		}
	}

	return source, errs
}

// siteDiffLimit is what one page's diff or schema may take of an answer.
const siteDiffLimit = 3000

// siteTextChange is what a save changes in a page's text and schema.org
// markup; nil when neither moved.
func siteTextChange(before, after *siteText) map[string]any {
	if after == nil {
		return nil
	}
	if before == nil {
		before = &siteText{}
	}
	out := map[string]any{}
	if diff := lineDiff(before.Markdown, after.Markdown); diff != "" {
		out["markdown_diff"] = truncateRunes(diff, siteDiffLimit)
	}
	was, _ := json.Marshal(before.Schema)
	is, _ := json.Marshal(after.Schema)
	if string(was) != string(is) && len(before.Schema)+len(after.Schema) > 0 {
		out["schema"] = after.Schema
		if len(is) > siteDiffLimit {
			out["schema"] = truncateRunes(string(is), siteDiffLimit)
		}
	}
	if len(out) == 0 {
		return nil
	}

	return out
}

// lineDiff is the lines that differ, "- " for the old and "+ " for the new,
// "…" where unchanged ones are left out; "" for equal texts.
func lineDiff(before, after string) string {
	a, b := textLines(before), textLines(after)
	start := 0
	for start < len(a) && start < len(b) && a[start] == b[start] {
		start++
	}
	a, b = a[start:], b[start:]
	for len(a) > 0 && len(b) > 0 && a[len(a)-1] == b[len(b)-1] {
		a, b = a[:len(a)-1], b[:len(b)-1]
	}
	// The table is quadratic: two long texts with nothing in common to trim
	// are shown as one replaced by the other.
	if len(a)*len(b) > 1<<20 {
		return strings.Join(slices.Concat(prefixed("- ", a), prefixed("+ ", b)), "\n")
	}
	common := make([][]int, len(a)+1)
	for i := range common {
		common[i] = make([]int, len(b)+1)
	}
	for i := len(a) - 1; i >= 0; i-- {
		for j := len(b) - 1; j >= 0; j-- {
			if a[i] == b[j] {
				common[i][j] = common[i+1][j+1] + 1
			} else {
				common[i][j] = max(common[i+1][j], common[i][j+1])
			}
		}
	}
	var out []string
	i, j := 0, 0
	for i < len(a) || j < len(b) {
		switch {
		case i < len(a) && j < len(b) && a[i] == b[j]:
			if len(out) > 0 && out[len(out)-1] != "…" {
				out = append(out, "…")
			}
			i++
			j++
		case j == len(b) || i < len(a) && common[i+1][j] >= common[i][j+1]:
			out = append(out, "- "+a[i])
			i++
		default:
			out = append(out, "+ "+b[j])
			j++
		}
	}

	return strings.Join(out, "\n")
}

func textLines(text string) []string {
	return slices.DeleteFunc(strings.Split(text, "\n"), func(l string) bool { return strings.TrimSpace(l) == "" })
}

func prefixed(prefix string, lines []string) []string {
	out := make([]string, len(lines))
	for i, l := range lines {
		out[i] = prefix + l
	}

	return out
}
