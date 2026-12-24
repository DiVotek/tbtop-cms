package tests

import (
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/DiVotek/tbtop-cms/go/cms"
	"go.laravel.com/db"
	"go.laravel.com/eventtest"
	"go.laravel.com/laraveltest"
	"go.laravel.com/model"
	"go.laravel.com/web"
	"go.laravel.com/webtest"
)

// formClient is the blog with a callback form (block cb1, blocking 555) and a
// survey (block sv1) on page 1.
func formClient(t *testing.T) *laraveltest.Client {
	t.Helper()
	client := blogClient(t)
	addBlocks(t, client, 1,
		map[string]any{"id": "cb1", "kind": "callback", "data": map[string]any{"blocked": "555"}},
		map[string]any{"id": "sv1", "kind": "survey", "data": map[string]any{"questions": []any{"Why?", "When?"}}},
	)

	return client
}

func addBlocks(t *testing.T, client *laraveltest.Client, pageID int64, blocks ...map[string]any) {
	t.Helper()
	ctx := client.Context()
	raw, err := db.Table("tbtop_pages").WhereEq("id", pageID).Value[string](ctx, "content")
	if err != nil {
		t.Fatal(err)
	}
	var content []any
	_ = json.Unmarshal([]byte(raw), &content)
	for _, b := range blocks {
		content = append(content, b)
	}
	encoded, _ := json.Marshal(content)
	if _, err := db.Table("tbtop_pages").WhereEq("id", pageID).Update(ctx, db.Values{"content": string(encoded)}); err != nil {
		t.Fatal(err)
	}
}

func submissions(t *testing.T, client *laraveltest.Client) int {
	t.Helper()
	n, err := db.Table("tbtop_form_submissions").Count(client.Context())
	if err != nil {
		t.Fatal(err)
	}

	return n
}

// payload is the stored payload text of block's submission.
// payload is the block's stored submission payload with its keys sorted, the
// form MySQL's JSON column gives it on every database; payload_order keeps
// the order.
func payload(t *testing.T, client *laraveltest.Client, block string) string {
	t.Helper()
	return jsonColumnOf(t, client, block, "payload")
}

func jsonColumnOf(t *testing.T, client *laraveltest.Client, block, column string) string {
	t.Helper()
	raw, err := db.Table("tbtop_form_submissions").WhereEq("block_id", block).Value[string](client.Context(), column)
	if err != nil {
		t.Fatal(err)
	}
	var v any
	if err := json.Unmarshal([]byte(raw), &v); err != nil {
		t.Fatalf("%s: %v", column, err)
	}
	sorted, _ := json.Marshal(v)

	return string(sorted)
}

func post(client *laraveltest.Client, block string, form url.Values) *webtest.Response {
	return client.WithoutRedirects().From("http://example.com/blog/first-post").Post("/_cms/forms/en/1/"+block, form)
}

// postIn is post from page 1 in locale.
func postIn(client *laraveltest.Client, locale, block string, form url.Values) *webtest.Response {
	return client.WithoutRedirects().From("http://example.com/"+locale+"/blog/first-post").Post("/_cms/forms/"+locale+"/1/"+block, form)
}

// A filled honeypot looks like success and keeps nothing.
func TestAFilledHoneypotIsDroppedQuietly(t *testing.T) {
	client := formClient(t)
	post(client, "01JGOLDEN00000000000FORM01", url.Values{
		"name": {"Bot"}, "email": {"bot@example.test"}, "message": {"spam"}, "website": {"http://spam.example"},
	}).AssertRedirect("http://example.com/blog/first-post")
	if n := submissions(t, client); n != 0 {
		t.Errorf("%d submissions stored, want none", n)
	}
}

// A missing page, block, or a block that is not a form answers 404.
func TestAnUnknownFormIsNotFound(t *testing.T) {
	client := formClient(t)
	for _, uri := range []string{"/_cms/forms/en/999/cb1", "/_cms/forms/en/1/nope", "/_cms/forms/en/x/cb1"} {
		client.Post(uri, url.Values{"phone": {"1"}}).AssertNotFound()
	}
}

// The handler's own save is the stored row; marking it moves the lead.
func TestAHandlerSavesAndMarksItsSubmission(t *testing.T) {
	client := formClient(t)
	post(client, "cb1", url.Values{"phone": {"123"}, "note": {"call after 6"}}).
		AssertRedirect("http://example.com/blog/first-post")
	if got := payload(t, client, "cb1"); got != `{"phone":"123"}` {
		t.Errorf("payload = %v, want only the phone (the note is inbox:\"-\")", got)
	}
	post(client, "cb1", url.Values{"phone": {"124"}, "note": {strings.Repeat("x", 201)}}).AssertInvalid("note")
	if got := column(t, client, "tbtop_form_submissions", "lead_status", "block_id", "cb1"); got != "processed" {
		t.Errorf("lead_status = %v, want processed", got)
	}
	if got := column(t, client, "tbtop_form_submissions", "status", "block_id", "cb1"); got != "handled" {
		t.Errorf("status = %v, want handled", got)
	}
}

// A stored submission is created through the model, so a host can listen.
func TestAStoredSubmissionDispatchesModelCreated(t *testing.T) {
	client := formClient(t)
	heard := eventtest.New(client, eventtest.Only(model.Created[cms.SubmissionRow]{}))
	post(client, "cb1", url.Values{"phone": {"123"}}).AssertRedirect("http://example.com/blog/first-post")
	heard.AssertDispatched(func(e model.Created[cms.SubmissionRow]) bool {
		phone, _ := e.Model.Payload().Get("phone")

		return e.Model.ID > 0 && e.Model.BlockID == "cb1" && e.Model.Kind == "callback" &&
			e.Model.Locale == "en" && e.Model.PageID != nil && *e.Model.PageID == 1 && phone == "123"
	})
}

// A failure after the save is the visitor's success and the row's failure.
func TestAFailureAfterTheSaveMarksTheRowFailed(t *testing.T) {
	client := formClient(t)
	post(client, "cb1", url.Values{"phone": {"000"}}).AssertRedirectBackWithoutErrors()
	if got := column(t, client, "tbtop_form_submissions", "status", "block_id", "cb1"); got != "failed" {
		t.Errorf("status = %v, want failed", got)
	}
	if got := column(t, client, "tbtop_form_submissions", "error", "block_id", "cb1"); got != "the CRM is down" {
		t.Errorf("error = %v", got)
	}
}

// A failure before the save keeps nothing and shows a generic error.
func TestAFailureBeforeTheSaveShowsAGenericError(t *testing.T) {
	client := formClient(t)
	post(client, "cb1", url.Values{"phone": {"999"}}).
		AssertInvalidMessage("form", "Sorry, we could not process your submission. Please try again.")
	// The host's lang/uk.json words the cms's string its own way.
	postIn(client, "uk", "cb1", url.Values{"phone": {"999"}}).
		AssertInvalidMessage("form", "Не вийшло надіслати заявку, спробуйте ще раз.")
	if n := submissions(t, client); n != 0 {
		t.Errorf("%d submissions stored, want none", n)
	}
}

// The request's rules, in the page's language, the block's checks and
// Authorize all answer the visitor.
func TestTheRequestAndTheBlockCheckASubmission(t *testing.T) {
	client := formClient(t)
	post(client, "cb1", url.Values{}).AssertInvalidMessage("phone", "The phone field is required.")
	// A Ukrainian page answers in Ukrainian: the message from the cms's
	// laravel-go translations, the field's label from the host's lang/uk.json.
	postIn(client, "uk", "cb1", url.Values{}).AssertInvalidMessage("phone", "Поле телефон обов’язкове.")
	// So does the summary of a JSON answer, and the stock form names its fields.
	addBlocks(t, client, 1, map[string]any{"id": "cf1", "kind": "ContactForm", "data": map[string]any{}})
	if got := client.PostJSON("/_cms/forms/uk/1/cf1", map[string]any{}).JSON[map[string]any]()["message"]; got != "Поле ім’я обов’язкове. (і ще 2 помилки)" {
		t.Errorf("the summary = %v", got)
	}
	post(client, "cb1", url.Values{"phone": {"555"}}).
		AssertInvalidMessage("phone", "This number cannot ask for a callback.")
	client.WithHeader("X-Banned", "1").Post("/_cms/forms/en/1/cb1", url.Values{"phone": {"1"}}).AssertForbidden()
	if n := submissions(t, client); n != 0 {
		t.Errorf("%d submissions stored, want none", n)
	}
}

// A Payload form keeps only the fields it labels, in their order.
func TestAPayloadFormKeepsItsLabeledFields(t *testing.T) {
	client := formClient(t)
	post(client, "sv1", url.Values{"q2": {"soon"}}).AssertInvalid("q1")
	post(client, "sv1", url.Values{"q2": {"soon"}, "q1": {"because"}, "extra": {"x"}}).AssertRedirectBackWithoutErrors()
	if got := payload(t, client, "sv1"); got != `{"q1":"because","q2":"soon"}` {
		t.Errorf("payload = %v", got)
	}
	if got := jsonColumnOf(t, client, "sv1", "payload_order"); got != `["q1","q2"]` {
		t.Errorf("payload_order = %v", got)
	}
}

// A form placed by reference reads its values from the shared block.
func TestASharedFormReadsTheSharedValues(t *testing.T) {
	client := formClient(t)
	ctx := client.Context()
	id, err := db.Table("tbtop_shared_blocks").InsertGetID(ctx, db.Values{
		"name": "Callback", "kind": "callback", "data": `{"blocked":"777"}`, "lock_version": 0,
		"created_at": "2026-01-15 10:00:00", "updated_at": "2026-01-15 10:00:00",
	})
	if err != nil {
		t.Fatal(err)
	}
	addBlocks(t, client, 1, map[string]any{"id": "cb2", "kind": "callback", "shared": id, "data": map[string]any{}})
	post(client, "cb2", url.Values{"phone": {"777"}}).AssertInvalid("phone")
	post(client, "cb2", url.Values{"phone": {"555"}}).AssertRedirectBackWithoutErrors()
}

// A host raises the submit route's upload limit with Config.Forms.Limits:
// an 18 MB file is over laravel-go's default 16 MiB, under the host's 20 MB.
func TestFormsLimitsSetTheSubmitUploadLimit(t *testing.T) {
	file := webtest.File{Field: "cv", Name: "cv.pdf", Content: make([]byte, 18<<20)}
	for _, tc := range []struct {
		name     string
		limits   web.Limits
		tooLarge bool
	}{
		{"default", web.Limits{}, true},
		{"20 MB", web.Limits{Uploads: 20 << 20}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			client := newClientOn(t, "storage/testing.sqlite", func(c *cms.Config) { c.Forms.Limits = tc.limits })
			seedScenario(t, client, "blog")
			addBlocks(t, client, 1, map[string]any{"id": "cb1", "kind": "callback", "data": map[string]any{"blocked": "555"}})
			res := client.WithoutRedirects().From("http://example.com/blog/first-post").
				Upload("/_cms/forms/en/1/cb1", url.Values{"phone": {"123"}}, file)
			if got := res.Status == http.StatusRequestEntityTooLarge; got != tc.tooLarge {
				t.Errorf("status %d, want 413: %v", res.Status, tc.tooLarge)
			}
		})
	}
}
