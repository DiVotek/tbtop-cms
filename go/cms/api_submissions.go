package cms

import (
	"fmt"
	"slices"

	"go.laravel.com/db"
)

/* The form submissions inbox through the API and MCP. Submissions hold what
visitors typed (names, emails, phones), so a token reaches them only with the
"submissions" ability, which no token has unless it was issued with
cms:api-token --submissions (IssueAPIToken with TokenSubmissions). A read
token with it lists them; a write token with it also deletes them. */

// TokenSubmissions is the token ability that opens the form submissions
// inbox (personal data) to the API and MCP. Sanctum's "*" does not grant it.
const TokenSubmissions = "submissions"

// can reports a token issued with ability.
func (t *apiToken) can(ability string) bool { return slices.Contains(t.row.abilities(), ability) }

// submissionsRefusal is the 403 of a token without TokenSubmissions.
func (a *apiCall) submissionsRefusal() *apiAnswer {
	if a.token.can(TokenSubmissions) {
		return nil
	}
	answer := apiMessage(403, "Form submissions hold visitors' personal data, and this token may not read them: issue one with cms:api-token --submissions.")

	return &answer
}

// submissions is GET forms/{form}/submissions: a form's submissions, newest
// first, 50 a page (per_page up to 100). form is the form block's kind;
// lead_status (new, read, processed, discarded) filters.
func (a *apiCall) submissions() (apiAnswer, error) {
	if refused := a.submissionsRefusal(); refused != nil {
		return *refused, nil
	}
	var errs apiErrors
	q := db.Table(tableSubmissions).WhereEq("kind", a.param("form"))
	per := perPage(a.input, &errs)
	if v, ok := a.input["lead_status"]; ok {
		status, _ := v.(string)
		if !slices.Contains(LeadStatuses, LeadStatus(status)) {
			errs.add("lead_status", msgInvalid("lead_status"))
		} else {
			q = q.WhereEq("lead_status", status)
		}
	}
	if !errs.empty() {
		return apiInvalid(&errs), nil
	}
	total, err := q.Count(a)
	if err != nil {
		return apiAnswer{}, err
	}
	page := pageNumber(a.input)
	rows, err := q.OrderByDesc("id").ForPage(int(page), int(per)).Get[SubmissionRow](a)
	if err != nil {
		return apiAnswer{}, err
	}
	data := []any{}
	for _, row := range rows {
		data = append(data, submissionJSON(row))
	}

	return apiJSON(200, Obj("data", data, "meta", pageMeta(page, per, int64(total)))), nil
}

// deleteSubmission is DELETE submissions/{id}, as the inbox's delete: the row
// goes, the audit log keeps that it went.
func (a *apiCall) deleteSubmission() (apiAnswer, error) {
	if refused := a.submissionsRefusal(); refused != nil {
		return *refused, nil
	}
	id, ok := asInteger(a.param("id"))
	if !ok {
		return apiMessage(404, "No such submission."), nil
	}
	found, err := db.Table(tableSubmissions).WhereEq("id", id).Exists(a)
	if err != nil {
		return apiAnswer{}, err
	}
	if !found {
		return apiMessage(404, fmt.Sprintf("There is no submission [%d].", id)), nil
	}
	if _, err := a.c.removeSubmissions(a, []int64{id}); err != nil {
		return apiAnswer{}, err
	}

	return apiAnswer{status: 204}, nil
}

// submissionJSON is one submission: where it came from, its delivery and
// lead status, and the fields in the order they were sent.
func submissionJSON(row SubmissionRow) *Object {
	return Obj(
		"id", row.ID, "form", row.Kind, "page_id", row.PageID, "block_id", row.BlockID, "locale", row.Locale,
		"status", string(row.Status), "lead_status", string(row.LeadStatus), "error", row.Error,
		"fields", row.Payload(), "created_at", isoTime(row.CreatedAt), "handled_at", isoTime(row.HandledAt),
	)
}
