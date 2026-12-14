package tests

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/laraveltest"
	"go.laravel.com/webtest"
)

// goldenToken is the blog's token: user 1, category 10, articles, every action.
const goldenToken = "1|golden-token"

const api = "/api/cms/v1"

// issue runs cms:api-token for a new admin and returns the bearer.
func issue(t testing.TB, client *laraveltest.Client, email, options string) string {
	t.Helper()
	adminUser(t, client, email)
	res := client.Command("cms:api-token " + email + " " + options).AssertSuccessful()
	lines := strings.Split(strings.TrimSpace(res.Stdout), "\n")

	return strings.TrimSpace(lines[len(lines)-1])
}

func body(t *testing.T, res *webtest.Response) map[string]any {
	t.Helper()
	var out map[string]any
	if err := json.Unmarshal([]byte(res.Body), &out); err != nil {
		t.Fatalf("not JSON (%d): %s", res.Status, truncate(res.Body))
	}

	return out
}

func status(t *testing.T, res *webtest.Response, want int) map[string]any {
	t.Helper()
	if res.Status != want {
		t.Fatalf("status %d, want %d: %s", res.Status, want, truncate(res.Body))
	}
	if want == 204 {
		return nil
	}

	return body(t, res)
}

func asJSON(v any) string {
	raw, _ := json.Marshal(v)

	return string(raw)
}

// No token, a wrong one, or one whose user lost admin access gets nothing.
func TestTheAPINeedsAValidTokenOfAnAdmin(t *testing.T) {
	client := blogClient(t)
	status(t, client.GetJSON(api+"/token"), 401)
	status(t, client.WithToken("1|wrong").GetJSON(api+"/token"), 401)
	status(t, client.WithToken(goldenToken).GetJSON(api+"/token"), 200)

	if _, err := db.Table("tbtop_user_profiles").WhereEq("user_id", "1").Delete(client.Context()); err != nil {
		t.Fatal(err)
	}
	got := status(t, client.WithToken(goldenToken).GetJSON(api+"/token"), 403)
	if got["message"] != "The token's user has no access to the CMS." {
		t.Errorf("message = %v", got["message"])
	}
}

// cms:api-token issues a token that acts as its user in the CMS: read and
// write by default, --read for a token that only reads.
func TestAReadOnlyTokenReadsEverythingAndWritesNothing(t *testing.T) {
	client := blogClient(t)
	as := client.WithToken(issue(t, client, "seo@example.test", "--read"))

	if got := status(t, as.GetJSON(api+"/token"), 200); got["access"] != "read" {
		t.Errorf("token = %v", got)
	}
	status(t, as.GetJSON(api+"/pages/12"), 200)
	status(t, as.GetJSON(api+"/pages/1"), 200)
	status(t, as.GetJSON(api+"/not-found"), 200)
	for _, res := range []map[string]any{
		status(t, as.PostJSON(api+"/pages", map[string]any{}), 403),
		status(t, as.PatchJSON(api+"/pages/11", map[string]any{"translations": map[string]any{"en": map[string]any{"name": "x"}}}), 403),
		status(t, as.PostJSON(api+"/pages/13/publish", nil), 403),
		status(t, as.DeleteJSON(api+"/pages/13"), 403),
	} {
		if res["message"] != "This token is read-only." {
			t.Errorf("refusal = %v", res)
		}
	}

	writer := client.WithToken(issue(t, client, "ed@example.test", ""))
	if got := status(t, writer.GetJSON(api+"/token"), 200); got["access"] != "write" {
		t.Errorf("default token = %v", got)
	}
	status(t, writer.PatchJSON(api+"/pages/11", map[string]any{
		"translations": map[string]any{"en": map[string]any{"seo": map[string]any{"title": "Fresh title"}}},
	}), 200)
	if got := column(t, client, "tbtop_pages", "updated_by", "id", 11); asJSON(got) != "3" {
		t.Errorf("updated_by = %v", got)
	}

	client.Command("cms:api-token nobody@example.test").AssertFailed().AssertErrorOutputContains("No user found")
}

// The token is an admin: it creates any registered type where the tree
// allows it, finds pages by text or change time, and unpublishes.
func TestAnAdminTokenCreatesAnyTypeAndUnpublishes(t *testing.T) {
	client := blogClient(t)
	client.TravelTo(time.Date(2026, 7, 1, 9, 0, 0, 0, time.UTC))
	as := client.WithToken(goldenToken)

	page := status(t, as.PostJSON(api+"/pages", map[string]any{
		"type": "page", "translations": map[string]any{"en": map[string]any{"name": "About us"}},
	}), 201)
	if page["type"] != "page" || page["parent_id"] != nil {
		t.Errorf("page = %v %v", page["type"], page["parent_id"])
	}
	category := status(t, as.PostJSON(api+"/pages", map[string]any{
		"type": "category", "translations": map[string]any{"en": map[string]any{"name": "News"}},
	}), 201)
	if category["type"] != "category" {
		t.Errorf("category = %v", category["type"])
	}
	if got := status(t, as.PostJSON(api+"/pages", map[string]any{
		"type": "nope", "translations": map[string]any{"en": map[string]any{"name": "x"}},
	}), 422); !strings.Contains(asJSON(got), "Page type [nope] is not registered.") {
		t.Errorf("unknown type: %v", got)
	}

	found := status(t, as.GetJSON(api+"/pages?q=ABOUT"), 200)["data"].([]any)
	if len(found) != 1 || found[0].(map[string]any)["id"] != page["id"] {
		t.Errorf("q=ABOUT found %v", found)
	}
	recent := status(t, as.GetJSON(api+"/pages?updated_since=2026-06-01T00:00:00Z"), 200)["data"].([]any)
	if len(recent) != 2 {
		t.Errorf("updated_since found %d pages, want the 2 just made", len(recent))
	}

	got := status(t, as.PostJSON(api+"/pages/11/unpublish", nil), 200)
	if got["status"] != "draft" {
		t.Errorf("unpublished page = %v", got["status"])
	}
	status(t, as.PostJSON(api+"/pages/11/unpublish", nil), 409)
	status(t, as.PostJSON(api+"/pages/1/unpublish", nil), 409)
	if res := client.Get("/blog/first-post"); res.Status != 404 {
		t.Errorf("the unpublished page answers %d", res.Status)
	}
	rows := auditRows(t, client)
	last := rows[len(rows)-1]
	if last.event() != "unpublished" || last.props()["via"] != "api" {
		t.Errorf("last audit = %s %v", last.event(), last.props())
	}
}

// A slug the author sends becomes the page's path, and its children follow.
func TestAChangedSlugMovesThePageAndItsChildren(t *testing.T) {
	client := blogClient(t)
	as := client.WithToken(issue(t, client, "ed@example.test", ""))

	page := status(t, as.PatchJSON(api+"/pages/11", map[string]any{
		"translations": map[string]any{"en": map[string]any{"slug": "A new start"}},
	}), 200)
	if url := page["url"].(map[string]any)["en"]; url != "http://localhost/blog/a-new-start" {
		t.Errorf("url = %v", url)
	}
	status(t, as.PatchJSON(api+"/pages/10", map[string]any{
		"translations": map[string]any{"uk": map[string]any{"slug": "Новини"}},
	}), 200)
	if got := column(t, client, "tbtop_page_slugs", "path", "page_id", 12, "locale", "uk"); got != "novini/drugii-dopis" {
		t.Errorf("child path = %v", got)
	}
	if res := client.Get("/uk/novini/drugii-dopis"); res.Status != 200 {
		t.Errorf("the moved child answers %d", res.Status)
	}
}

// Wrong input is a 422 with Laravel's messages, before anything is written.
func TestAWriteWithWrongInputIs422(t *testing.T) {
	client := blogClient(t)
	as := client.WithToken(goldenToken)
	got := status(t, as.PostJSON(api+"/pages", map[string]any{
		"translations": map[string]any{"en": map[string]any{"body": `<div class="x"><a href="javascript:alert(1)">x</a></div>`}},
		"author":       "me",
	}), 422)
	errs := got["errors"].(map[string]any)
	for key, want := range map[string]string{
		"parent_id":            "The parent id field is required.",
		"translations.en.name": "The translations.en.name field is required.",
		"translations.en.body": "The HTML may use only p, br, h2, h3, h4, ul, ol, li, strong, em, b, i, s, u, code, pre, a, blockquote, figure, img; found: div.",
		"author":               "The API does not accept author.",
	} {
		if list, _ := errs[key].([]any); len(list) == 0 || list[0] != want {
			t.Errorf("%s: %v, want %q", key, errs[key], want)
		}
	}
	if !strings.HasPrefix(got["message"].(string), "The parent id field is required. (and ") {
		t.Errorf("message = %v", got["message"])
	}
	if n, _ := db.Table("tbtop_pages").Count(client.Context()); n != 6 {
		t.Errorf("%d pages, want the 6 seeded", n)
	}
	got = status(t, as.PostJSON(api+"/pages", map[string]any{
		"parent_id": 1, "translations": map[string]any{"en": map[string]any{"name": "x"}},
	}), 422)
	if !strings.Contains(asJSON(got), "cannot contain a [article] child") {
		t.Errorf("an article under home: %v", got)
	}
}

// A line break inside a paragraph is allowed and stored as a linebreak.
func TestTheAPIAcceptsALineBreakInABody(t *testing.T) {
	client := blogClient(t)
	as := client.WithToken(goldenToken)
	status(t, as.PatchJSON(api+"/pages/11", map[string]any{
		"translations": map[string]any{"en": map[string]any{"body": `<p>Line one<br>Line two</p>`}},
	}), 200)
	if stored := asJSON(column(t, client, "tbtop_pages", "body", "id", 11)); !strings.Contains(stored, `"type":"linebreak"`) {
		t.Fatalf("stored body = %v", stored)
	}
	page := status(t, as.GetJSON(api+"/pages/11"), 200)
	if body := page["translations"].(map[string]any)["en"].(map[string]any)["body"].(string); !strings.Contains(body, "Line one<br>Line two") {
		t.Errorf("API body = %s", body)
	}
}

// A code block and inline formats read from the API write back unchanged.
func TestACodeBlockAndInlineFormatsRoundTrip(t *testing.T) {
	client := blogClient(t)
	as := client.WithToken(goldenToken)
	html := `<pre><code>go test ./...</code></pre><p><b>bold</b> <i>it</i> <s>gone</s> <u>under</u> <code>x := 1</code></p>`
	status(t, as.PatchJSON(api+"/pages/11", map[string]any{
		"translations": map[string]any{"en": map[string]any{"body": html}},
	}), 200)
	page := status(t, as.GetJSON(api+"/pages/11"), 200)
	read := page["translations"].(map[string]any)["en"].(map[string]any)["body"].(string)
	for _, want := range []string{"<pre><code>go test ./...</code></pre>", "<strong>bold</strong>", "<em>it</em>", "<s>gone</s>", "<u>under</u>", "<code>x := 1</code>"} {
		if !strings.Contains(read, want) {
			t.Errorf("API body lacks %s: %s", want, read)
		}
	}
	status(t, as.PatchJSON(api+"/pages/11", map[string]any{
		"translations": map[string]any{"en": map[string]any{"body": read}},
	}), 200)
}

// Publish needs a name in every locale the site shows; delete takes drafts only.
func TestPublishAndDeleteThroughTheAPI(t *testing.T) {
	client := blogClient(t)
	as := client.WithToken(goldenToken)

	got := status(t, as.PostJSON(api+"/pages/13/publish", map[string]any{}), 422)
	if _, ok := got["errors"].(map[string]any)["translations.uk.name"]; !ok {
		t.Errorf("errors = %v", got["errors"])
	}
	status(t, as.PatchJSON(api+"/pages/13", map[string]any{
		"translations": map[string]any{"uk": map[string]any{"name": "Чернетка"}},
	}), 200)
	page := status(t, as.PostJSON(api+"/pages/13/publish", map[string]any{}), 200)
	if page["status"] != "published" || page["display_state"] != "published" {
		t.Errorf("published page = %v %v", page["status"], page["display_state"])
	}
	status(t, as.PostJSON(api+"/pages/13/publish", map[string]any{}), 409)
	status(t, as.DeleteJSON(api+"/pages/12"), 409)

	created := status(t, as.PostJSON(api+"/pages", map[string]any{
		"parent_id": 10, "translations": map[string]any{"en": map[string]any{"name": "Short lived"}},
	}), 201)
	id := int64(created["id"].(float64))
	status(t, as.DeleteJSON(api+"/pages/"+asJSON(id)), 204)
	status(t, as.GetJSON(api+"/pages/"+asJSON(id)), 404)
}

func insertHit(t *testing.T, client *laraveltest.Client, locale, path string, hits int) {
	t.Helper()
	at := "2026-01-15 09:00:00"
	if err := db.Table("tbtop_not_found_hits").Insert(client.Context(), db.Values{
		"locale": locale, "path": path, "path_hash": path, "hits": hits,
		"first_seen_at": at, "last_seen_at": at, "is_ignored": false, "created_at": at, "updated_at": at,
	}); err != nil {
		t.Fatal(err)
	}
}

// The 404 log and redirects need their own abilities; a token deletes only
// the redirects it made.
func TestTheNotFoundLogAndRedirectsThroughTheAPI(t *testing.T) {
	client := blogClient(t)
	insertHit(t, client, "en", "old-post", 7)
	insertHit(t, client, "en", "wp-login", 2)
	as := client.WithToken(issue(t, client, "seo@example.test", ""))

	list := status(t, as.GetJSON(api+"/not-found?min_hits=5"), 200)
	if data := list["data"].([]any); len(data) != 1 || data[0].(map[string]any)["path"] != "old-post" {
		t.Errorf("not-found = %v", list)
	}
	status(t, as.PostJSON(api+"/not-found/2/ignore", nil), 200)
	if n := len(status(t, as.GetJSON(api+"/not-found"), 200)["data"].([]any)); n != 1 {
		t.Errorf("%d active hits after ignore, want 1", n)
	}
	status(t, as.GetJSON(api+"/not-found?state=nope"), 422)

	bad := status(t, as.PostJSON(api+"/redirects", map[string]any{"from_path": "x", "to_path": "blog/draft-post", "locale": "en"}), 422)
	if _, ok := bad["errors"].(map[string]any)["to_path"]; !ok {
		t.Errorf("a draft target: %v", bad)
	}
	made := status(t, as.PostJSON(api+"/redirects", map[string]any{"from_path": "/old-post", "to_path": "/blog/first-post", "locale": "en"}), 201)
	if made["is_own"] != true || made["from_path"] != "old-post" || made["status_code"] != float64(301) {
		t.Errorf("redirect = %v", made)
	}
	hit := status(t, as.GetJSON(api+"/not-found?state=all&min_hits=5"), 200)["data"].([]any)[0].(map[string]any)
	if hit["is_ignored"] != true || hit["has_redirect"] != true {
		t.Errorf("the hit = %v", hit)
	}
	if n := len(status(t, as.GetJSON(api+"/redirects"), 200)["data"].([]any)); n != 2 {
		t.Errorf("%d redirects, want the seeded one and the new one", n)
	}
	status(t, as.DeleteJSON(api+"/redirects/1"), 403)
	status(t, as.DeleteJSON(api+"/redirects/"+asJSON(made["id"])), 204)
}
