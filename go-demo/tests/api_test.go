package tests

import (
	"encoding/json"
	"strings"
	"testing"

	"go.laravel.com/db"
	"go.laravel.com/laraveltest"
	"go.laravel.com/webtest"
)

// goldenToken is the blog's token: user 1, category 10, articles, every action.
const goldenToken = "1|golden-token"

const api = "/api/cms/v1"

// issue runs cms:api-token for a new admin and returns the bearer.
func issue(t *testing.T, client *laraveltest.Client, email, options string) string {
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

// cms:api-token issues a narrow token: its pages, actions and field groups hold.
func TestANarrowTokenReachesOnlyWhatItNames(t *testing.T) {
	client := blogClient(t)
	bearer := issue(t, client, "seo@example.test", "--pages=11 --actions=read,update --fields=seo")
	as := client.WithToken(bearer)

	got := status(t, as.GetJSON(api+"/token"), 200)
	if asJSON(got["pages"]) != "[11]" || asJSON(got["actions"]) != `["read","update"]` || asJSON(got["fields"]) != `["seo"]` {
		t.Errorf("token = %v", got)
	}
	status(t, as.GetJSON(api+"/pages/12"), 403)
	if got := status(t, as.PostJSON(api+"/pages", map[string]any{}), 403); got["message"] != "Invalid ability provided." {
		t.Errorf("create: %v", got)
	}
	denied := status(t, as.PatchJSON(api+"/pages/11", map[string]any{
		"translations": map[string]any{"en": map[string]any{"name": "New", "seo": map[string]any{"title": "T"}}},
	}), 403)
	if asJSON(denied["fields"]) != `["translations.en.name"]` {
		t.Errorf("denied = %v", denied)
	}
	page := status(t, as.PatchJSON(api+"/pages/11", map[string]any{
		"translations": map[string]any{"en": map[string]any{"seo": map[string]any{"title": "Fresh title"}}},
	}), 200)
	if title := page["translations"].(map[string]any)["en"].(map[string]any)["seo"].(map[string]any)["title"]; title != "Fresh title" {
		t.Errorf("seo title = %v", title)
	}
	if got := column(t, client, "tbtop_pages", "updated_by", "id", 11); asJSON(got) != "2" {
		t.Errorf("updated_by = %v", got)
	}

	client.Command("cms:api-token nobody@example.test --pages=1").AssertFailed().AssertErrorOutputContains("No user found")
	client.Command("cms:api-token seo@example.test --parents=11").AssertFailed().AssertErrorOutputContains("These ids are not categories: 11.")
}

// A slug the author sends becomes the page's path, and its children follow.
func TestAChangedSlugMovesThePageAndItsChildren(t *testing.T) {
	client := blogClient(t)
	as := client.WithToken(issue(t, client, "ed@example.test", "--pages=10,11"))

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
		"translations.en.body": "The HTML may use only p, h2, h3, h4, ul, ol, li, strong, em, a, blockquote; found: div.",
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
	}), 403)
	if got["message"] != "This token may not reach this page." {
		t.Errorf("parent out of reach: %v", got)
	}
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
	if got := status(t, client.WithToken(goldenToken).GetJSON(api+"/not-found"), 403); got["message"] != "This token lacks the ability this endpoint needs." {
		t.Errorf("pages token: %v", got)
	}
	as := client.WithToken(issue(t, client, "seo@example.test", "--site=notfound:read,notfound:write,redirects:read,redirects:write"))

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
