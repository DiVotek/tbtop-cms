package cms

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"math/big"
	neturl "net/url"
	"strconv"
	"strings"
	"time"

	"go.laravel.com/httpclient"
	"go.laravel.com/queue"
)

/* The server's senders: GA4 Measurement Protocol, Meta Conversions API and a
server-side GTM (its GA4 Measurement Protocol client), plain HTTP from a
queued job, one job per target so a retry never sends twice to the one that
took it. */

const (
	ga4Endpoint  = "https://www.google-analytics.com/mp/collect"
	metaEndpoint = "https://graph.facebook.com/v26.0"
)

// SendAnalytics sends one event to one target: "ga4", "meta" or "sgtm".
type SendAnalytics struct {
	Event  AnalyticsEvent `json:"event"`
	Target string         `json:"target"`
}

// JobName names the job on the queue.
func (SendAnalytics) JobName() string { return "tbtop-cms.analytics.send" }

// JobOptions: 5 attempts over about an hour; a platform drops events older
// than a few days, so later ones would be lost anyway.
func (SendAnalytics) JobOptions() queue.Options {
	return queue.Options{Tries: 5, Backoff: []time.Duration{10 * time.Second, time.Minute, 10 * time.Minute, time.Hour}}
}

// errRefused is a 4xx: the request is wrong and a retry gets the same answer.
var errRefused = errors.New("analytics: refused")

// Handle sends the event with the settings as they are now.
func (j SendAnalytics) Handle(ctx context.Context) error {
	c := From(ctx)
	set, err := c.analyticsSettings(ctx)
	if err != nil {
		return err
	}
	var url string
	var body any
	switch j.Target {
	case "ga4":
		if set.ga4ID == "" || set.ga4Secret == "" {
			return nil
		}
		url = ga4Endpoint + "?" + neturl.Values{"measurement_id": {set.ga4ID}, "api_secret": {set.ga4Secret}}.Encode()
		body = ga4Body(j.Event, set.ga4ID, set.consentOf(j.Event.Visitor), false)
	case "sgtm":
		if set.sgtmURL == "" {
			return nil
		}
		url = set.sgtmURL + "/mp/collect?" + neturl.Values{"measurement_id": {cmpOr(set.ga4ID, "G-CMS")}}.Encode()
		body = ga4Body(j.Event, set.ga4ID, set.consentOf(j.Event.Visitor), true)
	case "meta":
		if set.pixelID == "" || set.capiToken == "" {
			return nil
		}
		url = metaEndpoint + "/" + neturl.PathEscape(set.pixelID) + "/events?" + neturl.Values{"access_token": {set.capiToken}}.Encode()
		body = metaBody(j.Event, set.metaTestCode)
	default:
		return nil
	}
	err = postAnalytics(ctx, url, body, j.Target == "sgtm")
	if errors.Is(err, errRefused) {
		report(ctx, err, "sending an analytics event", "cms.analytics.target", j.Target, "cms.analytics.event", j.Event.Name)

		return nil
	}

	return err
}

// Failed logs the event the last attempt lost.
func (j SendAnalytics) Failed(ctx context.Context, err error) error {
	slog.WarnContext(ctx, "analytics.failed", "target", j.Target, "event", j.Event.Name, "id", j.Event.ID, "error", err)

	return nil
}

func postAnalytics(ctx context.Context, url string, body any, guarded bool) error {
	raw, err := json.Marshal(body)
	if err != nil {
		return err
	}
	req := httpclient.Body(raw, "application/json").Headers(map[string]string{"User-Agent": "tbtop-cms-analytics"}).
		Timeout(10 * time.Second)
	if guarded {
		// The editor typed the address: public ones only, as for webhooks.
		req = req.Transport(webhookTransport)
	}
	res, err := req.Post(ctx, url)
	if err != nil {
		return err
	}
	if res.Status >= 400 && res.Status < 500 {
		return fmt.Errorf("%w: HTTP %d: %.300s", errRefused, res.Status, res.Body)
	}
	if res.Status >= 300 {
		return fmt.Errorf("analytics: HTTP %d", res.Status)
	}

	return nil
}

func cmpOr(a, b string) string {
	if a != "" {
		return a
	}

	return b
}

// ga4Body is a Measurement Protocol request. For a server-side GTM it also
// carries what a Meta tag there needs: event_id, the user agent and Meta's
// cookies, under the names of Meta's sGTM tag.
func ga4Body(e AnalyticsEvent, ga4ID string, consent Consent, sgtm bool) map[string]any {
	v := e.Visitor
	params := map[string]any{}
	for k, val := range e.Params {
		params[k] = val
	}
	params["event_id"] = e.ID
	params["engagement_time_msec"] = 1
	if id := v.Sessions[ga4ID]; id != "" {
		params["session_id"] = id
	}
	if v.PageURL != "" {
		params["page_location"] = v.PageURL
	}
	if sgtm {
		params["user_agent"] = v.UserAgent
		if v.FBP != "" {
			params["x-fb-ck-fbp"] = v.FBP
		}
		if v.FBC != "" {
			params["x-fb-ck-fbc"] = v.FBC
		}
	}
	clientID := v.ClientID
	if clientID == "" {
		// No browser behind it (an import, a call): GA4 needs some client.
		n, _ := rand.Int(rand.Reader, big.NewInt(1<<31))
		clientID = strconv.FormatInt(n.Int64(), 10) + "." + strconv.FormatInt(e.Time.Unix(), 10)
	}
	granted := map[bool]string{true: "GRANTED", false: "DENIED"}
	body := map[string]any{
		"client_id":        clientID,
		"timestamp_micros": e.Time.UnixMicro(),
		"consent":          map[string]any{"ad_user_data": granted[consent.Marketing], "ad_personalization": granted[consent.Marketing]},
		"events":           []any{map[string]any{"name": e.Name, "params": params}},
	}
	if v.IP != "" {
		body["ip_override"] = v.IP
	}
	userData := map[string]any{}
	if email := normalizeEmail(e.User.Email); email != "" {
		userData["sha256_email_address"] = []string{sha(email)}
	}
	if phone := phoneDigits(e.User.Phone); phone != "" {
		userData["sha256_phone_number"] = []string{sha("+" + phone)}
	}
	if len(userData) > 0 && consent.Marketing {
		body["user_data"] = userData
	}

	return body
}

// metaNames are Meta's standard events for the GA4 names.
var metaNames = map[string]string{
	"page_view": "PageView", "view_item": "ViewContent", "add_to_cart": "AddToCart", "add_to_wishlist": "AddToWishlist",
	"begin_checkout": "InitiateCheckout", "add_payment_info": "AddPaymentInfo", "purchase": "Purchase",
	"generate_lead": "Lead", "sign_up": "CompleteRegistration", "view_search_results": "Search", "search": "Search",
	"contact": "Contact", "subscribe": "Subscribe",
}

// metaBody is a Conversions API request: the event in Meta's names, the user
// data hashed, GA4's params mapped to custom_data.
func metaBody(e AnalyticsEvent, testCode string) map[string]any {
	v := e.Visitor
	name := metaNames[e.Name]
	if name == "" {
		name = e.Name
	}
	user := map[string]any{}
	set := func(key, value string) {
		if value != "" {
			user[key] = value
		}
	}
	set("client_ip_address", v.IP)
	set("client_user_agent", v.UserAgent)
	set("fbp", v.FBP)
	set("fbc", v.FBC)
	if email := normalizeEmail(e.User.Email); email != "" {
		user["em"] = []string{sha(email)}
	}
	if phone := phoneDigits(e.User.Phone); phone != "" {
		user["ph"] = []string{sha(phone)}
	}
	if id := strings.TrimSpace(e.User.ExternalID); id != "" {
		user["external_id"] = []string{sha(id)}
	}
	event := map[string]any{
		"event_name": name, "event_time": e.Time.Unix(), "event_id": e.ID, "action_source": "website",
		"user_data": user, "custom_data": metaCustomData(e.Params),
	}
	if v.PageURL != "" {
		event["event_source_url"] = v.PageURL
	}
	body := map[string]any{"data": []any{event}}
	if testCode != "" {
		body["test_event_code"] = testCode
	}

	return body
}

// metaCustomData maps GA4 params: value, currency, transaction_id → order_id,
// items → contents and content_ids; the rest go as they are.
func metaCustomData(params map[string]any) map[string]any {
	out := map[string]any{}
	for k, v := range params {
		switch k {
		case "transaction_id":
			out["order_id"] = v
		case "items":
			items, _ := v.([]any)
			if items == nil {
				if typed, ok := v.([]map[string]any); ok {
					for _, it := range typed {
						items = append(items, it)
					}
				}
			}
			var ids []any
			var contents []any
			num := 0.0
			for _, raw := range items {
				it := asMap(raw)
				id := it["item_id"]
				ids = append(ids, id)
				content := map[string]any{"id": id}
				if q, ok := number(it["quantity"]); ok {
					content["quantity"] = q
					num += q
				}
				if p, ok := number(it["price"]); ok {
					content["item_price"] = p
				}
				contents = append(contents, content)
			}
			if len(ids) > 0 {
				out["content_ids"], out["contents"], out["content_type"] = ids, contents, "product"
				out["num_items"] = num
			}
		default:
			out[k] = v
		}
	}

	return out
}

func number(v any) (float64, bool) {
	switch n := v.(type) {
	case int:
		return float64(n), true
	case int64:
		return float64(n), true
	case float64:
		return n, true
	case json.Number:
		f, err := n.Float64()
		return f, err == nil
	case string:
		f, err := strconv.ParseFloat(n, 64)
		return f, err == nil
	}

	return 0, false
}

func normalizeEmail(email string) string { return strings.ToLower(strings.TrimSpace(email)) }

func phoneDigits(phone string) string {
	var b strings.Builder
	for _, r := range phone {
		if r >= '0' && r <= '9' {
			b.WriteRune(r)
		}
	}

	return b.String()
}

func sha(text string) string {
	sum := sha256.Sum256([]byte(text))

	return hex.EncodeToString(sum[:])
}
