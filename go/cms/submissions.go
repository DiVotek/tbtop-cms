package cms

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"time"
	"unicode/utf8"

	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/web"
)

/* The inbox of visitor form submissions (tbtop_form_submissions) and what a
form block's handler gets: SubmitContext and its Save. */

// SubmissionStatus is where a submission's delivery stands.
type SubmissionStatus string

// The delivery statuses of a submission.
const (
	SubmissionPending    SubmissionStatus = "pending"
	SubmissionProcessing SubmissionStatus = "processing"
	SubmissionHandled    SubmissionStatus = "handled"
	SubmissionFailed     SubmissionStatus = "failed"
)

// LeadStatus is where a submission sits in the manager's workflow; only
// LeadNew counts as unread.
type LeadStatus string

// The lead statuses, in workflow order.
const (
	LeadNew       LeadStatus = "new"
	LeadRead      LeadStatus = "read"
	LeadProcessed LeadStatus = "processed"
	LeadDiscarded LeadStatus = "discarded"
)

// LeadStatuses are the lead statuses in workflow order.
var LeadStatuses = []LeadStatus{LeadNew, LeadRead, LeadProcessed, LeadDiscarded}

// SubmissionRow is a tbtop_form_submissions row, and the model a stored
// submission is created through: a host hears a new one with
//
//	laravel.Listen(func(ctx context.Context, e model.Created[cms.SubmissionRow]) error {
//		fields := e.Model.Payload() // Kind, Locale, PageID and BlockID beside it
//		...
//	})
type SubmissionRow struct {
	ID           int64            `db:"id"`
	PageID       *int64           `db:"page_id"`
	BlockID      string           `db:"block_id"`
	Kind         string           `db:"kind"`
	Locale       string           `db:"locale"`
	RawPayload   string           `db:"payload"`
	PayloadOrder *string          `db:"payload_order"`
	Status       SubmissionStatus `db:"status"`
	LeadStatus   LeadStatus       `db:"lead_status"`
	Error        *string          `db:"error"`
	HandledAt    *time.Time       `db:"handled_at"`
	CreatedAt    *time.Time       `db:"created_at"`
	UpdatedAt    *time.Time       `db:"updated_at"`
}

// TableName is the model's table.
func (SubmissionRow) TableName() string { return tableSubmissions }

// Payload is the submitted fields in the order they were sent.
func (r SubmissionRow) Payload() *Object {
	values := asMap(decodeJSON(&r.RawPayload))
	out := &Object{}
	var order []string
	if r.PayloadOrder != nil {
		_ = json.Unmarshal([]byte(*r.PayloadOrder), &order)
	}
	for _, key := range order {
		if v, ok := values[key]; ok {
			out.Set(key, v)
		}
	}
	for _, key := range sortedKeys(values) {
		if _, ok := out.Get(key); !ok {
			out.Set(key, values[key])
		}
	}

	return out
}

// SubmitContext is where a submission came from, and the way into the inbox.
type SubmitContext struct {
	context.Context
	// Request is the visitor's request; nil on an admin's retry.
	Request       *web.Request
	Locale        string
	DefaultLocale string
	Page          *PageRow

	c       *CMS
	blockID string
	kind    string
	// retry is the stored row an admin's retry runs for; 0 on a submit.
	retry int64
	// saved is set once Save ran: the row's id, 0 when storing is off.
	saved   bool
	savedID int64
}

// BlockID is the placed block's id on the page or in a layout.
func (sc *SubmitContext) BlockID() string { return sc.blockID }

// Kind is the block's kind.
func (sc *SubmitContext) Kind() string { return sc.kind }

// Submission is a submission Save stored.
type Submission struct {
	// ID is the row's id; 0 when storing is off.
	ID int64
	sc *SubmitContext
}

// Save stores the submission in the inbox: what v marshals to (a JSON
// object), with the page, block, kind and locale. A field tagged inbox:"-"
// is bound and checked as usual but left out of the stored object (a consent
// box, a captcha token); json:"-" would not do, since laravel-go never binds
// such a field. An admin's retry decodes the stored object back into the
// request, the left-out fields at their zero value. A [web.Upload] in v is
// stored as its name and size only: store the file yourself first and save
// its path. With Config.Forms.Discard it stores nothing. A second call hands
// back the same submission.
func (sc *SubmitContext) Save(v any) (*Submission, error) {
	if sc.saved {
		return &Submission{ID: sc.savedID, sc: sc}, nil
	}
	id := sc.retry
	if id == 0 && !sc.c.cfg.Forms.Discard {
		var err error
		if id, err = sc.c.store.insertSubmission(sc, v); err != nil {
			return nil, err
		}
	}
	sc.saved, sc.savedID = true, id

	return &Submission{ID: id, sc: sc}, nil
}

// Mark moves the submission in the manager's workflow (new → processed, …).
// Does nothing when storing is off.
func (s *Submission) Mark(status LeadStatus) error {
	if s.ID == 0 {
		return nil
	}

	return s.sc.c.store.updateSubmissions(s.sc, []int64{s.ID}, db.Values{"lead_status": status})
}

// insertSubmission stores v's JSON object, its keys' order beside it.
func (store) insertSubmission(sc *SubmitContext, v any) (int64, error) {
	raw, err := marshal(v)
	if err != nil {
		return 0, err
	}
	order, err := objectKeys(raw)
	if err != nil {
		return 0, err
	}
	if raw, order, err = withoutInboxFields(raw, order, inboxDropped(reflect.TypeOf(v))); err != nil {
		return 0, err
	}
	orderJSON, _ := marshal(order)
	at := now(sc)

	pageID, payloadOrder := sc.Page.ID, string(orderJSON)
	row := SubmissionRow{
		PageID: &pageID, BlockID: sc.blockID, Kind: sc.kind, Locale: sc.Locale,
		RawPayload: string(raw), PayloadOrder: &payloadOrder,
		Status: SubmissionPending, LeadStatus: LeadNew,
		CreatedAt: &at, UpdatedAt: &at,
	}
	// Through the model, so a host hears model.Created[cms.SubmissionRow].
	if err := model.Create(sc, &row); err != nil {
		return 0, err
	}

	return row.ID, nil
}

// objectKeys are a JSON object's keys in order.
func objectKeys(raw []byte) ([]string, error) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	if t, err := dec.Token(); err != nil || t != json.Delim('{') {
		return nil, errors.New("a form's request must marshal to a JSON object")
	}
	keys := []string{}
	for dec.More() {
		t, err := dec.Token()
		if err != nil {
			return nil, err
		}
		keys = append(keys, t.(string))
		var skip json.RawMessage
		if err := dec.Decode(&skip); err != nil {
			return nil, err
		}
	}

	return keys, nil
}

func (store) submission(ctx context.Context, id int64) (*SubmissionRow, error) {
	return firstRow[SubmissionRow](ctx, db.Table(tableSubmissions).WhereEq("id", id))
}

// updateSubmissions sets values (and updated_at) on the rows of ids.
func (store) updateSubmissions(ctx context.Context, ids []int64, values db.Values) error {
	if len(ids) == 0 {
		return nil
	}
	values["updated_at"] = now(ctx)
	_, err := db.Table(tableSubmissions).WhereIn("id", ids).Update(ctx, values)

	return err
}

// claimSubmission moves a row from one delivery status to processing; false
// when another run took it first.
func (store) claimSubmission(ctx context.Context, id int64, from SubmissionStatus, staleBefore *time.Time) (bool, error) {
	q := db.Table(tableSubmissions).WhereEq("id", id).WhereEq("status", from)
	if staleBefore != nil {
		q = q.WhereLt("updated_at", *staleBefore)
	}
	n, err := q.Update(ctx, db.Values{"status": SubmissionProcessing, "updated_at": now(ctx)})

	return n > 0, err
}

func (store) deleteSubmissions(ctx context.Context, ids []int64) (int64, error) {
	if len(ids) == 0 {
		return 0, nil
	}

	return db.Table(tableSubmissions).WhereIn("id", ids).Delete(ctx)
}

// leadText is a payload value as a lead's text; "" when blank or not a scalar.
func leadText(v any) string {
	switch t := v.(type) {
	case string:
		return strings.TrimSpace(t)
	case float64:
		return formatNumber(t)
	case bool:
		if t {
			return "1"
		}
	}

	return ""
}

// LeadName is the name field of a submission's payload.
func LeadName(payload *Object) string {
	v, _ := payload.Get("name")

	return leadText(v)
}

// LeadContact is how to reach the lead: the email, else a phone a custom form
// collects.
func LeadContact(payload *Object) string {
	email, _ := payload.Get("email")
	if s := leadText(email); s != "" {
		return s
	}
	phone, _ := payload.Get("phone")

	return leadText(phone)
}

// LeadLabel is who sent a submission: "name · email", either one, or the
// first value cut to 60 characters.
func LeadLabel(payload *Object) string {
	nameV, _ := payload.Get("name")
	emailV, _ := payload.Get("email")
	name, email := leadText(nameV), leadText(emailV)
	switch {
	case name != "" && email != "":
		return name + " · " + email
	case name != "":
		return name
	case email != "":
		return email
	}
	for _, key := range payload.Keys() {
		v, _ := payload.Get(key)
		if first := leadText(v); first != "" {
			if utf8.RuneCountInString(first) > 60 {
				return string([]rune(first)[:59]) + "…"
			}

			return first
		}
	}

	return ""
}

// inboxDropped are the JSON names of t's fields tagged inbox:"-", embedded
// structs' included.
func inboxDropped(t reflect.Type) map[string]bool {
	for t != nil && t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	out := map[string]bool{}
	if t == nil || t.Kind() != reflect.Struct {
		return out
	}
	for i := range t.NumField() {
		f := t.Field(i)
		name, _, _ := strings.Cut(f.Tag.Get("json"), ",")
		if f.Anonymous && name == "" {
			for k := range inboxDropped(f.Type) {
				out[k] = true
			}

			continue
		}
		if f.Tag.Get("inbox") != "-" || !f.IsExported() || name == "-" {
			continue
		}
		if name == "" {
			name = f.Name
		}
		out[name] = true
	}

	return out
}

// withoutInboxFields drops the dropped keys from a JSON object and its order.
func withoutInboxFields(raw []byte, order []string, dropped map[string]bool) ([]byte, []string, error) {
	if len(dropped) == 0 {
		return raw, order, nil
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil {
		return nil, nil, err
	}
	var buf bytes.Buffer
	buf.WriteByte('{')
	kept := []string{}
	for _, key := range order {
		if dropped[key] {
			continue
		}
		if len(kept) > 0 {
			buf.WriteByte(',')
		}
		name, _ := json.Marshal(key)
		buf.Write(name)
		buf.WriteByte(':')
		buf.Write(fields[key])
		kept = append(kept, key)
	}
	buf.WriteByte('}')

	return buf.Bytes(), kept, nil
}
