package tests

import (
	"strings"
	"testing"

	"go.laravel.com/db"
)

// A form's submissions reach the API and MCP only through a token issued
// with --submissions: they hold visitors' personal data.
func TestSubmissionsNeedATokenWithTheSubmissionsAbility(t *testing.T) {
	client := formClient(t)
	client.Post(contactForm, ada)
	plain := client.WithToken(issue(t, client, "plain@example.test", ""))
	if got := status(t, plain.GetJSON(api+"/forms/ContactForm/submissions"), 403); !strings.Contains(asJSON(got), "--submissions") {
		t.Errorf("a plain token = %v", got)
	}
	status(t, plain.DeleteJSON(api+"/submissions/1", nil), 403)
	if got, isErr := toolCall(t, client, issue(t, client, "agent@example.test", ""), "cms.submissions.list", map[string]any{"form": "ContactForm"}); !isErr ||
		!strings.Contains(asJSON(got), "--submissions") {
		t.Errorf("cms.submissions.list with a plain token = %v", got)
	}

	reader := client.WithToken(issue(t, client, "reader@example.test", "--read --submissions"))
	res := reader.GetJSON(api + "/forms/ContactForm/submissions")
	if !strings.Contains(res.Body, `"fields":{"name":"Ada","email":"ada@example.test","message":"Hello <there>"}`) {
		t.Errorf("fields not in the order sent: %s", res.Body)
	}
	got := status(t, res, 200)
	list := got["data"].([]any)
	if len(list) != 1 {
		t.Fatalf("submissions = %v", got)
	}
	one := list[0].(map[string]any)
	if one["form"] != "ContactForm" || one["lead_status"] != "new" || one["fields"].(map[string]any)["email"] != "ada@example.test" {
		t.Errorf("submission = %v", one)
	}
	if got := status(t, reader.GetJSON(api+"/forms/ContactForm/submissions?lead_status=read"), 200); len(got["data"].([]any)) != 0 {
		t.Errorf("lead_status=read = %v", got["data"])
	}
	status(t, reader.GetJSON(api+"/forms/ContactForm/submissions?lead_status=gone"), 422)
	status(t, reader.DeleteJSON(api+"/submissions/1", nil), 403)

	bearer := issue(t, client, "owner@example.test", "--submissions")
	if got, isErr := toolCall(t, client, bearer, "cms.submissions.list", map[string]any{"form": "ContactForm"}); isErr || len(got["items"].([]any)) != 1 {
		t.Errorf("cms.submissions.list = %v", got)
	}
	if got, isErr := toolCall(t, client, bearer, "cms.submissions.delete", map[string]any{"id": 1}); isErr {
		t.Errorf("cms.submissions.delete = %v", got)
	}
	if n, _ := db.Table("tbtop_form_submissions").Count(client.Context()); n != 0 {
		t.Errorf("%d submissions left", n)
	}
	status(t, client.WithToken(bearer).DeleteJSON(api+"/submissions/1", nil), 404)
	if rows := auditRows(t, client); rows[len(rows)-1].event() != "deleted" {
		t.Errorf("the delete is not audited: %v", rows[len(rows)-1].event())
	}
}
