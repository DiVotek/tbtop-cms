package cms

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net/netip"
	neturl "net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	laravel "go.laravel.com"
	"go.laravel.com/console"
	"go.laravel.com/crypt"
	"go.laravel.com/db"
	"go.laravel.com/httpclient"
	"go.laravel.com/model"
	"go.laravel.com/queue"
	"go.laravel.com/schema"
	"go.laravel.com/str"
)

/* Webhooks (opt-in, Config.Webhooks): the cms tells other systems
what changed, signed the Standard Webhooks way (webhook-id,
webhook-timestamp, webhook-signature "v1,{base64 HMAC-SHA256 of
id.timestamp.body}" with the whsec_ secret). Events come from the model events
the cms's writes fire, after the commit; each one is a row in
tbtop_webhook_deliveries, sent by a queued job with backoff. The body is thin
({type, timestamp, data: {id, ...}}): a receiver that needs the page reads it
through the API. Sends dial public addresses only (webhook_dial.go).
Delivery is at least once: a retry after a lost answer sends the same
webhook-id again, and a receiver dedupes by it. The tables'
migration is registered only with Config.Webhooks. */

const (
	tableWebhooks          = "tbtop_webhooks"
	tableWebhookDeliveries = "tbtop_webhook_deliveries"
)

// WebhookEvents are the events a webhook can take ("*" takes all).
var WebhookEvents = []string{
	"page.created", "page.updated", "page.published", "page.unpublished", "page.trashed", "page.restored", "page.deleted",
	"form.submitted",
}

// WebhookRow is a tbtop_webhooks row.
type WebhookRow struct {
	ID        int64      `db:"id"`
	URL       string     `db:"url"`
	Secret    string     `db:"secret"`
	RawEvents string     `db:"events"`
	IsActive  bool       `db:"is_active"`
	CreatedAt *time.Time `db:"created_at"`
	UpdatedAt *time.Time `db:"updated_at"`
}

func (w WebhookRow) takes(event string) bool {
	var events []string
	_ = json.Unmarshal([]byte(w.RawEvents), &events)

	return slices.Contains(events, "*") || slices.Contains(events, event)
}

// WebhookDeliveryRow is one event to one webhook.
type WebhookDeliveryRow struct {
	ID             int64      `db:"id"`
	WebhookID      int64      `db:"webhook_id"`
	MessageID      string     `db:"message_id"`
	Event          string     `db:"event"`
	Payload        string     `db:"payload"`
	Status         string     `db:"status"`
	Attempts       int64      `db:"attempts"`
	ResponseStatus *int64     `db:"response_status"`
	Error          *string    `db:"error"`
	CreatedAt      *time.Time `db:"created_at"`
	DeliveredAt    *time.Time `db:"delivered_at"`
}

func createWebhookTables(ctx context.Context) error {
	if err := createIfMissing(ctx, tableWebhooks, func(t *schema.Blueprint) {
		t.ID()
		t.String("url").Length(2048)
		// Encrypted with the app key.
		t.Text("secret")
		t.JSON("events")
		t.Boolean("is_active").Default(true)
		t.Timestamps()
	}); err != nil {
		return err
	}

	return createIfMissing(ctx, tableWebhookDeliveries, func(t *schema.Blueprint) {
		t.ID()
		t.BigInteger("webhook_id").Unsigned().Index()
		t.String("message_id").Unique()
		t.String("event")
		t.JSON("payload")
		t.String("status").Default("pending").Index()
		t.Integer("attempts").Unsigned().Default(0)
		t.Integer("response_status").Nullable()
		t.Text("error").Nullable()
		t.Timestamp("created_at").Nullable()
		t.Timestamp("delivered_at").Nullable()
	})
}

// NewWebhookSecret is a fresh whsec_ secret.
func NewWebhookSecret() string {
	key := make([]byte, 24)
	_, _ = rand.Read(key)

	return "whsec_" + base64.StdEncoding.EncodeToString(key)
}

// SignWebhook is the webhook-signature of body sent as id at ts under secret.
func SignWebhook(secret, id string, ts int64, body []byte) (string, error) {
	key, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(secret, "whsec_"))
	if err != nil {
		return "", fmt.Errorf("cms: the webhook secret is not whsec_ base64: %w", err)
	}
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte(id + "." + strconv.FormatInt(ts, 10) + "."))
	mac.Write(body)

	return "v1," + base64.StdEncoding.EncodeToString(mac.Sum(nil)), nil
}

// literalPrivateHost catches the obvious mistakes at add time (localhost, a
// private IP); the send itself is guarded at dial time.
func literalPrivateHost(raw string) bool {
	u, err := neturl.Parse(raw)
	if err != nil {
		return false
	}
	host := u.Hostname()
	if host == "localhost" || strings.HasSuffix(host, ".localhost") {
		return true
	}
	ip, err := netip.ParseAddr(host)

	return err == nil && !publicAddr(ip)
}

// AddWebhook stores a webhook to url for events (nil: all); it returns its
// id and secret, shown once.
func (c *CMS) AddWebhook(ctx context.Context, url string, events []string) (int64, string, error) {
	if !isWebURL(url) {
		return 0, "", fmt.Errorf("cms: %q is not an http(s) URL", url)
	}
	if literalPrivateHost(url) {
		return 0, "", fmt.Errorf("cms: %q points at a non-public address", url)
	}
	if len(events) == 0 {
		events = []string{"*"}
	}
	for _, e := range events {
		if e != "*" && !slices.Contains(WebhookEvents, e) {
			return 0, "", fmt.Errorf("cms: unknown webhook event %q (known: %s)", e, strings.Join(WebhookEvents, ", "))
		}
	}
	secret := NewWebhookSecret()
	sealed, err := crypt.EncryptString(ctx, secret)
	if err != nil {
		return 0, "", err
	}
	at := now(ctx)
	id, err := db.Table(tableWebhooks).InsertGetID(ctx, db.Values{
		"url": url, "secret": sealed, "events": jsonColumn(events), "is_active": true, "created_at": at, "updated_at": at,
	})

	return id, secret, err
}

// webhookListeners turn the cms's model events into deliveries.
func (c *CMS) webhookListeners() []laravel.Listener {
	page := func(p PageRow) map[string]any {
		return map[string]any{"id": p.ID, "type": p.Type, "status": p.Status, "parent_id": p.ParentID, "external_id": p.ExternalID}
	}

	return []laravel.Listener{
		laravel.Listen(func(ctx context.Context, e model.Created[PageRow]) error {
			return c.queueWebhooks(ctx, "page.created", page(e.Model))
		}),
		laravel.Listen(func(ctx context.Context, e model.Updated[PageRow]) error {
			return c.queueWebhooks(ctx, pageEvent(e), page(e.Model))
		}),
		laravel.Listen(func(ctx context.Context, e model.Deleted[PageRow]) error {
			return c.queueWebhooks(ctx, "page.deleted", page(e.Model))
		}),
		laravel.Listen(func(ctx context.Context, e model.Created[SubmissionRow]) error {
			return c.queueWebhooks(ctx, "form.submitted", map[string]any{"id": e.Model.ID})
		}),
	}
}

// pageEvent names a page update, one event per write: a trash move wins
// over a status change in the same write (the cms never does both at once;
// a receiver reads the page for its status), else updated.
func pageEvent(e model.Updated[PageRow]) string {
	if _, ok := e.Changed("deleted_at"); ok {
		if e.Model.DeletedAt != nil {
			return "page.trashed"
		}

		return "page.restored"
	}
	if _, ok := e.Changed("status"); ok {
		if e.Model.Status == "published" {
			return "page.published"
		}

		return "page.unpublished"
	}

	return "page.updated"
}

// queueWebhooks stores a delivery of event to every active webhook that
// takes it and queues it. On the sync driver the send runs here, inside the
// visitor's submit or the editor's save: a receiver that is down must not
// fail them, nor keep the event from the next webhook. The delivery's row
// holds the error.
func (c *CMS) queueWebhooks(ctx context.Context, event string, data map[string]any) error {
	hooks, err := db.Table(tableWebhooks).WhereEq("is_active", true).Get[WebhookRow](ctx)
	if err != nil || len(hooks) == 0 {
		return err
	}
	at := now(ctx)
	payload := jsonColumn(map[string]any{"type": event, "timestamp": at.UTC().Format(time.RFC3339), "data": data})
	for _, hook := range hooks {
		if !hook.takes(event) {
			continue
		}
		id, err := db.Table(tableWebhookDeliveries).InsertGetID(ctx, db.Values{
			"webhook_id": hook.ID, "message_id": "msg_" + str.ULID(), "event": event, "payload": payload,
			"status": "pending", "attempts": 0, "created_at": at,
		})
		if err != nil {
			return err
		}
		if _, err := queue.Dispatch(ctx, DeliverWebhook{ID: id}); err != nil {
			// Still pending: the job never ran, so nothing else marks the row.
			slog.WarnContext(ctx, "cms.webhook.dispatch_failed", "delivery", id, "error", err)
			if _, err := db.Table(tableWebhookDeliveries).WhereEq("id", id).WhereEq("status", "pending").
				Update(ctx, db.Values{"status": "failed", "error": err.Error()}); err != nil {
				return err
			}
		}
	}

	return nil
}

// DeliverWebhook sends one delivery; a non-2xx answer or no answer is
// retried with backoff.
type DeliverWebhook struct {
	ID int64 `json:"id"`
}

// JobName names the job on the queue.
func (DeliverWebhook) JobName() string { return "tbtop-cms.webhooks.deliver" }

// JobOptions: 6 attempts over about a day.
func (DeliverWebhook) JobOptions() queue.Options {
	return queue.Options{Tries: 6, Backoff: []time.Duration{10 * time.Second, time.Minute, 10 * time.Minute, time.Hour, 6 * time.Hour}}
}

var errWebhookGone = errors.New("cms: the webhook or its delivery is gone")

// Handle sends the delivery.
func (j DeliverWebhook) Handle(ctx context.Context) error {
	delivery, err := firstRow[WebhookDeliveryRow](ctx, db.Table(tableWebhookDeliveries).WhereEq("id", j.ID))
	if err != nil || delivery == nil || delivery.Status == "delivered" {
		return err
	}
	hook, err := firstRow[WebhookRow](ctx, db.Table(tableWebhooks).WhereEq("id", delivery.WebhookID))
	if err != nil {
		return err
	}
	if hook == nil || !hook.IsActive {
		return j.finish(ctx, "failed", nil, errWebhookGone)
	}
	secret, err := crypt.DecryptString(ctx, hook.Secret)
	if err != nil {
		return j.finish(ctx, "failed", nil, err)
	}
	ts := now(ctx).Unix()
	body := []byte(delivery.Payload)
	signature, err := SignWebhook(secret, delivery.MessageID, ts, body)
	if err != nil {
		return j.finish(ctx, "failed", nil, err)
	}
	res, err := httpclient.Body(body, "application/json").Headers(map[string]string{
		"webhook-id": delivery.MessageID, "webhook-timestamp": strconv.FormatInt(ts, 10), "webhook-signature": signature,
		"User-Agent": "tbtop-cms-webhooks",
	}).Transport(webhookTransport).Timeout(10*time.Second).Post(ctx, hook.URL)
	if err != nil {
		return j.attempt(ctx, nil, err)
	}
	status := int64(res.Status)
	if res.Status < 200 || res.Status >= 300 {
		return j.attempt(ctx, &status, fmt.Errorf("HTTP %d", res.Status))
	}

	return j.finish(ctx, "delivered", &status, nil)
}

// attempt records a failed attempt and returns err so the queue retries.
func (j DeliverWebhook) attempt(ctx context.Context, status *int64, err error) error {
	_, uerr := db.Table(tableWebhookDeliveries).WhereEq("id", j.ID).Update(ctx, db.Values{
		"attempts": db.Raw("attempts + 1"), "response_status": status, "error": err.Error(),
	})

	return errors.Join(err, uerr)
}

func (j DeliverWebhook) finish(ctx context.Context, status string, code *int64, cause error) error {
	values := db.Values{"status": status, "attempts": db.Raw("attempts + 1"), "response_status": code}
	if cause != nil {
		values["error"] = cause.Error()
	} else {
		values["delivered_at"] = now(ctx)
	}
	_, err := db.Table(tableWebhookDeliveries).WhereEq("id", j.ID).Update(ctx, values)

	return err
}

// Failed marks the delivery failed after its last attempt.
func (j DeliverWebhook) Failed(ctx context.Context, err error) error {
	slog.WarnContext(ctx, "cms.webhook.failed", "delivery", j.ID, "error", err)
	_, uerr := db.Table(tableWebhookDeliveries).WhereEq("id", j.ID).WhereEq("status", "pending").
		Update(ctx, db.Values{"status": "failed"})

	return uerr
}

type webhookAddCommand struct{ events string }

func (*webhookAddCommand) Name() string { return "cms:webhook:add" }
func (*webhookAddCommand) Description() string {
	return "Add a webhook: the cms POSTs signed events to URL (Standard Webhooks)"
}
func (*webhookAddCommand) Arguments() []laravel.Argument {
	return []laravel.Argument{{Name: "URL", Description: "Where the events go", Required: true}}
}

func (cmd *webhookAddCommand) Flags(flags *flag.FlagSet) {
	flags.StringVar(&cmd.events, "events", "*", "Comma-separated `events` (page.published,form.submitted…), * for all")
}

func (cmd *webhookAddCommand) Run(ctx context.Context, out *console.Console) error {
	var events []string
	for _, e := range strings.Split(cmd.events, ",") {
		if e = strings.TrimSpace(e); e != "" {
			events = append(events, e)
		}
	}
	id, secret, err := From(ctx).AddWebhook(ctx, out.Args[0], events)
	if err != nil {
		out.Error(err.Error())

		return console.Exit(1)
	}
	out.Info(fmt.Sprintf("Webhook %d. Its signing secret, shown once:", id))
	out.Line(secret)

	return nil
}
