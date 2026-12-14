package tests

import (
	"regexp"
	"strings"
	"testing"

	"github.com/DiVotek/tbtop/packages/go/admin/admintest"
)

var previewLinkPattern = regexp.MustCompile(`http://[^/"]+/blog/draft-post\?expires=\d+(?:&|\\u0026)signature=[0-9a-f]+`)

// A draft answers only to a cms admin or a signed link, as a noindex preview
// without the markdown twin's Link; the editor hands out that link.
func TestADraftAnswersToItsPreviewLink(t *testing.T) {
	guest := formClient(t)
	admin := guest.ActingAs(adminUser(t, guest, "admin@example.com"))
	panel := admintest.New(t, admin.Client, "/admin")

	guest.Get("/blog/draft-post").AssertStatus(404)

	res := admin.WithHeader("X-Inertia", "true").Get("/blog/draft-post").AssertOK()
	if !strings.Contains(res.Body, `"isPreview":true`) {
		t.Errorf("an admin's view of a draft is no preview: %s", truncate(res.Body))
	}
	if got := res.Header.Get("X-Robots-Tag"); got != "noindex" {
		t.Errorf("X-Robots-Tag = %q, want noindex", got)
	}
	if got := res.Header.Get("Link"); got != "" {
		t.Errorf("a preview advertises %q", got)
	}

	pageEditor(panel, 11).AssertActionHidden("pagePreviewLink")
	body := pageEditor(panel, 13).OpenAction("pagePreviewLink").Response().Body
	link := strings.ReplaceAll(previewLinkPattern.FindString(body), `&`, "&")
	if link == "" {
		t.Fatalf("the preview modal has no signed link: %s", truncate(body))
	}
	path := strings.TrimPrefix(link, link[:strings.Index(link, "/blog")])
	guest.Get(path).AssertOK()
	guest.Get(strings.Replace(path, "signature=", "signature=0", 1)).AssertStatus(404)
}
