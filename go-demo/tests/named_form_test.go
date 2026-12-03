package tests

import (
	"errors"
	"fmt"
	"net/url"
	"strings"
	"sync"
	"testing"

	"github.com/DiVotek/tbtop/packages/go/admin"
	"github.com/DiVotek/tbtop/packages/go/admin/admintest"
	"go.laravel.com/db"
	"go.laravel.com/laraveltest"

	"github.com/DiVotek/tbtop-cms/go/cms"

	"demo/bootstrap"
	"demo/host"
)

/* A port of PHP NamedFormTest: a cms.NamedForm posts by its name from any
live page that does not place it (PHP HasForm + Forms). */

// namedOrder is PHP's NamedFormBlock: a form only a template renders. It
// records the Input its hooks get, and its CRM is down for 000.
type namedOrder struct {
	cms.Accepts[host.ServiceOrderRequest]
}

var namedOrderSeen struct {
	sync.Mutex
	inputs []cms.Input
}

func (namedOrder) Kind() string               { return "ServiceOrder" }
func (namedOrder) Form(*admin.S) []admin.Node { return nil }
func (namedOrder) FormName() string           { return "ServiceOrder" }

func (namedOrder) Handle(sc *cms.SubmitContext, in cms.Input, r *host.ServiceOrderRequest) error {
	namedOrderSeen.Lock()
	namedOrderSeen.inputs = append(namedOrderSeen.inputs, in)
	namedOrderSeen.Unlock()
	if _, err := sc.Save(r); err != nil {
		return err
	}
	if r.Phone == "000" {
		return errors.New("crm down")
	}

	return nil
}

// promoWithOrder is the promo layout whose template renders the order form.
type promoWithOrder struct{ host.Promo }

func (promoWithOrder) ResolveData(rc *cms.ResolveContext, _ cms.Input) (map[string]any, error) {
	props, err := rc.FormProps[namedOrder]()

	return map[string]any{"order": props}, err
}

// namedClient is a scenario's database with namedOrder registered and the
// promo layout rendering it.
func namedClient(t *testing.T, scenario string) *laraveltest.Client {
	t.Helper()
	namedOrderSeen.Lock()
	namedOrderSeen.inputs = nil
	namedOrderSeen.Unlock()
	client := laraveltest.New(t,
		bootstrap.OptionsWith(func(c *cms.Config) {
			c.Blocks = append(c.Blocks, namedOrder{})
			c.Layouts = []cms.Layout{promoWithOrder{}}
		}, nil),
		laraveltest.Env(map[string]string{
			"APP_ENV": "testing", "DATABASE_URL": "sqlite:storage/testing.sqlite", "APP_URL": "http://localhost",
			"APP_DEBUG": "false", "CACHE_STORE": "memory", "SESSION_DRIVER": "memory",
		}),
		laraveltest.RefreshDatabase,
	)
	var input goldenInput
	readJSON(t, fixtures+"/"+scenario+"/input.json", &input)
	seed(t, client, input)

	return client
}

// asService makes the blog's first post (page 11) a service, whose
// template renders the demo's ServiceOrder form.
func asService(t *testing.T, client *laraveltest.Client) {
	t.Helper()
	exec(t, client, func() error {
		_, err := db.Table("tbtop_pages").WhereEq("id", 11).Update(client.Context(), db.Values{"subtype": "service", "fields": `{"price":"100 EUR"}`})

		return err
	})
}

func pageFields(t *testing.T, client *laraveltest.Client, uri string) map[string]any {
	t.Helper()
	page, _ := inertiaProps(t, client, uri)["page"].(map[string]any)
	fields, _ := page["fields"].(map[string]any)

	return fields
}

// A page type's template gets the form's props and the form posts from a
// page that places no block of it.
func TestANamedFormPostsFromAPageThatDoesNotPlaceIt(t *testing.T) {
	client := formClient(t)
	asService(t, client)
	fields := pageFields(t, client, "/blog/first-post")
	if got := asJSON(fields["order"]); got != `{"action":"http://localhost/_cms/forms/en/11/service-order","honeypotField":"website"}` {
		t.Fatalf("page.fields.order = %s (fields %v)", got, fields)
	}
	if fields["price"] != "100 EUR" {
		t.Errorf("the service's own fields are gone: %v", fields)
	}
	client.WithoutRedirects().From("http://localhost/blog/first-post").
		Post("/_cms/forms/en/11/service-order", url.Values{"phone": {"+380"}}).
		AssertRedirect("http://localhost/blog/first-post")
	for col, want := range map[string]string{"page_id": "11", "block_id": "service-order", "kind": "service-order", "status": "handled"} {
		if got := fmt.Sprint(column(t, client, "tbtop_form_submissions", col, "id", 1)); got != want {
			t.Errorf("%s = %v, want %v", col, got, want)
		}
	}
}

// The handler of a form posted by name gets an empty Input.
func TestANamedFormIsHandledWithNoEditorValues(t *testing.T) {
	client := namedClient(t, "blog")
	client.WithoutRedirects().Post("/_cms/forms/en/1/ServiceOrder", url.Values{"phone": {"+380"}}).AssertRedirect("http://localhost")
	namedOrderSeen.Lock()
	defer namedOrderSeen.Unlock()
	if len(namedOrderSeen.inputs) != 1 || namedOrderSeen.inputs[0] == nil || len(namedOrderSeen.inputs[0]) != 0 {
		t.Errorf("Handle got %v, want one empty Input", namedOrderSeen.inputs)
	}
}

// The request's rules check a submit by name; nothing is kept.
func TestANamedFormIsValidatedByItsRequest(t *testing.T) {
	client := formClient(t)
	client.WithoutRedirects().From("http://localhost/").Post("/_cms/forms/en/1/service-order", url.Values{}).AssertInvalid("phone")
	if n := submissions(t, client); n != 0 {
		t.Errorf("%d submissions stored, want none", n)
	}
}

// A named form on a page that is not live is not found.
func TestANamedFormDoesNotPostFromADraft(t *testing.T) {
	client := formClient(t)
	client.Post("/_cms/forms/en/13/service-order", url.Values{"phone": {"+380"}}).AssertNotFound()
	if n := submissions(t, client); n != 0 {
		t.Errorf("%d submissions stored, want none", n)
	}
}

// A form block without FormName is reachable only where it is placed.
func TestAFormBlockIsNotReachableByItsKind(t *testing.T) {
	client := formClient(t)
	for _, kind := range []string{"callback", "survey", "ContactForm"} {
		client.Post("/_cms/forms/en/1/"+kind, url.Values{"phone": {"1"}}).AssertNotFound()
	}
	if n := submissions(t, client); n != 0 {
		t.Errorf("%d submissions stored, want none", n)
	}
}

// A placed row whose id is the form's name wins over the name.
func TestAPlacedRowWinsOverAFormName(t *testing.T) {
	client := formClient(t)
	addBlocks(t, client, 1, map[string]any{"id": "service-order", "kind": "callback", "data": map[string]any{"blocked": "555"}})
	post(client, "service-order", url.Values{"phone": {"555"}}).AssertInvalidMessage("phone", "This number cannot ask for a callback.")
}

// A layout's template renders the form too; it posts from the page the
// layout wraps.
func TestALayoutRendersANamedForm(t *testing.T) {
	client := namedClient(t, "landing")
	body := client.WithHeader("X-Inertia", "true").Get("/about-us").AssertOK().Body
	if !strings.Contains(body, `"order":{"action":"http://localhost/_cms/forms/en/1/ServiceOrder","honeypotField":"website"}`) {
		t.Fatalf("the layout has no order form:\n%s", truncate(body))
	}
	client.WithoutRedirects().Post("/_cms/forms/en/1/ServiceOrder", url.Values{"phone": {"+380"}}).AssertRedirect("http://localhost")
	if got := column(t, client, "tbtop_form_submissions", "block_id", "id", 1); got != "ServiceOrder" {
		t.Errorf("block_id = %v", got)
	}
}

// An admin's retry finds a form posted by name through its name, and runs
// its handler again with no editor values.
func TestARetryFindsANamedFormByItsName(t *testing.T) {
	client := namedClient(t, "blog")
	client.Post("/_cms/forms/en/11/ServiceOrder", url.Values{"phone": {"000"}})
	if got := column(t, client, "tbtop_form_submissions", "status", "id", 1); got != "failed" {
		t.Fatalf("status = %v, want failed", got)
	}
	client = client.ActingAs(adminUser(t, client, "admin@example.com"))
	panel := admintest.New(t, client.Client, "/admin")
	panel.Page("cms/submissions/{submission}", admintest.Params{"submission": 1}).
		CallAction("retrySubmission").AssertNotified("Retry failed: crm down", "error")
	namedOrderSeen.Lock()
	defer namedOrderSeen.Unlock()
	if len(namedOrderSeen.inputs) != 2 || len(namedOrderSeen.inputs[1]) != 0 {
		t.Errorf("the retry did not run the handler with an empty Input: %v", namedOrderSeen.inputs)
	}
}

// The inbox names a named form's fields by its FieldLabels.
func TestTheInboxLabelsANamedFormsFields(t *testing.T) {
	client, panel := blogAdmin(t)
	client.Post("/_cms/forms/en/1/service-order", url.Values{"phone": {"+380"}})
	body := panel.Page("cms/submissions/{submission}", admintest.Params{"submission": 1}).AssertOK().Response().Body
	for _, want := range []string{`"Phone number"`, `"+380"`} {
		if !strings.Contains(body, want) {
			t.Errorf("the submission page lacks %s", want)
		}
	}
}
