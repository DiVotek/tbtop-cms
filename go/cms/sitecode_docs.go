package cms

import (
	"regexp"
	"strings"

	"github.com/DiVotek/tbtop-cms/go/cms/uisdk"
)

// uiDocsSize is how much of a docs page one answer holds: a component's page
// is up to 60 KB, most of it variations.
const uiDocsSize = 9000

var uiGuides = []string{"parts-and-composition", "styling-and-animation", "state-and-events", "popups", "lists-and-menus", "forms", "server-rendering"}

var docHeading = regexp.MustCompile(`(?m)^## (.+)$`)

// uiDocs is a page of @ui-sdk/react's docs: whole sections from the top up to
// uiDocsSize, the headings of the rest under more.
func (a *apiCall) uiDocs() (apiAnswer, error) {
	page, _ := a.input["page"].(string)
	page = strings.TrimSuffix(strings.TrimPrefix(page, "@ui-sdk/react/"), ".md")
	if page == "" {
		guides := []string{}
		for _, g := range uiGuides {
			if _, ok := uisdk.Doc(g); ok {
				guides = append(guides, g)
			}
		}

		return apiJSON(200, map[string]any{"version": uisdk.Version(), "components": uisdk.Names(), "guides": guides}), nil
	}
	text, ok := uisdk.Doc("components/" + page)
	if !ok {
		text, ok = uisdk.Doc(page)
	}
	if !ok {
		return siteRefused(404, "No docs page ["+page+"]: call cms.files.uiDocs without page for the list."), nil
	}
	// The docs are the library's, for a build of your own; here the cms adds
	// the layer to the site's stylesheet and refuses the import.
	text = strings.ReplaceAll(text, "@import \"@ui-sdk/core/layer.css\";", "/* The cms adds the ui-sdk layer to theme.css's output itself: do not import @ui-sdk/core/layer.css (a save refuses it). */")
	starts := docHeading.FindAllStringSubmatchIndex(text, -1)
	section := func(i int) string {
		end := len(text)
		if i+1 < len(starts) {
			end = starts[i+1][0]
		}

		return text[starts[i][0]:end]
	}
	if want, _ := a.input["section"].(string); want != "" {
		for i, s := range starts {
			if strings.EqualFold(text[s[2]:s[3]], want) {
				return apiJSON(200, map[string]any{"page": page, "text": section(i)}), nil
			}
		}
	}
	intro := text
	if len(starts) > 0 {
		intro = text[:starts[0][0]]
	}
	more := []string{}
	for i, s := range starts {
		title := text[s[2]:s[3]]
		if title == "Installation" {
			continue
		}
		if part := section(i); len(more) == 0 && len(intro)+len(part) <= uiDocsSize {
			intro += part
		} else {
			more = append(more, title)
		}
	}

	return apiJSON(200, map[string]any{"page": page, "text": intro, "more": more}), nil
}
