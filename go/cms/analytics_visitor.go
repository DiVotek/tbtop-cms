package cms

import (
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"go.laravel.com/cookie"
	"go.laravel.com/web"
)

// ConsentCookie is the cookie the site's consent banner writes (the cms's
// TS helper does): the granted categories joined by "." ("analytics.marketing",
// "analytics"), or "none". The cms reads it on the server; it is not
// encrypted, since the browser writes it.
const ConsentCookie = "cms_consent"

// Visitor is the browser an event happened in, as the platforms match it:
// GA4's client and session, Meta's browser and click ids, the address and
// the user agent, and the visitor's consent. Store it with a cart or an
// order (it marshals to JSON) to track a later server event, such as a paid
// webhook, as the same visitor: it cannot be read back afterwards.
type Visitor struct {
	// ClientID is GA4's client_id, from the _ga cookie.
	ClientID string `json:"clientId,omitempty"`
	// Sessions are GA4's session ids by measurement id (G-XXXX), from the
	// _ga_XXXX cookies.
	Sessions map[string]string `json:"sessions,omitempty"`
	// FBP and FBC are Meta's _fbp and _fbc cookies; FBC is made from a
	// fbclid in the URL when the cookie is not there yet.
	FBP string `json:"fbp,omitempty"`
	FBC string `json:"fbc,omitempty"`
	// IP and UserAgent are the request's.
	IP        string `json:"ip,omitempty"`
	UserAgent string `json:"userAgent,omitempty"`
	// PageURL is the page the event happened on: the URL of a GET, the
	// Referer of a form post.
	PageURL string `json:"pageUrl,omitempty"`
	// Consent is what the visitor chose in the banner (ConsentCookie).
	Consent Consent `json:"consent"`
}

// Consent is a visitor's choice. Without Decided, a site that asks for
// consent counts both as denied.
type Consent struct {
	Decided   bool `json:"decided"`
	Analytics bool `json:"analytics"`
	Marketing bool `json:"marketing"`
}

func (v Visitor) empty() bool {
	return v.ClientID == "" && v.FBP == "" && v.IP == "" && v.UserAgent == "" && !v.Consent.Decided
}

// VisitorOf is the visitor of r, read from its cookies and headers.
func VisitorOf(r *web.Request) Visitor {
	v := Visitor{IP: r.IP(), UserAgent: r.Header.Get("User-Agent")}
	// The raw header: these cookies are the browser's, never encrypted.
	cookies, _ := http.ParseCookie(r.Header.Get("Cookie"))
	for _, ck := range cookies {
		ck.Value = cookie.Unescape(ck.Value)
		switch name := ck.Name; {
		case name == "_ga":
			v.ClientID = gaClientID(ck.Value)
		case strings.HasPrefix(name, "_ga_"):
			if id := gaSessionID(ck.Value); id != "" {
				if v.Sessions == nil {
					v.Sessions = map[string]string{}
				}
				v.Sessions["G-"+strings.TrimPrefix(name, "_ga_")] = id
			}
		case name == "_fbp":
			v.FBP = ck.Value
		case name == "_fbc":
			v.FBC = ck.Value
		case name == ConsentCookie:
			v.Consent = parseConsent(ck.Value)
		}
	}
	if r.Method == http.MethodGet || r.Method == http.MethodHead {
		scheme := "http"
		if r.IsSecure() {
			scheme = "https"
		}
		v.PageURL = scheme + "://" + r.Host + r.URL.RequestURI()
	} else {
		v.PageURL = r.Header.Get("Referer")
	}
	if v.FBC == "" {
		v.FBC = fbcFromURL(v.PageURL, time.Now())
	}

	return v
}

// gaClientID is the client id in a _ga cookie: GA1.1.123.456 → 123.456.
func gaClientID(cookie string) string {
	parts := strings.Split(cookie, ".")
	if len(parts) < 4 {
		return ""
	}

	return parts[len(parts)-2] + "." + parts[len(parts)-1]
}

// gaSessionID is the session id in a _ga_XXXX cookie, of either format:
// GS1.1.1700000000.3… or GS2.1.s1700000000$o3….
func gaSessionID(cookie string) string {
	parts := strings.SplitN(cookie, ".", 3)
	if len(parts) < 3 {
		return ""
	}
	rest := parts[2]
	if strings.HasPrefix(parts[0], "GS2") {
		rest = strings.TrimPrefix(rest, "s")
		rest, _, _ = strings.Cut(rest, "$")
	} else {
		rest, _, _ = strings.Cut(rest, ".")
	}
	if _, err := strconv.ParseInt(rest, 10, 64); err != nil {
		return ""
	}

	return rest
}

// fbcFromURL is Meta's fbc for a fbclid in raw: fb.1.{ms}.{fbclid}.
func fbcFromURL(raw string, at time.Time) string {
	u, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	id := u.Query().Get("fbclid")
	if id == "" {
		return ""
	}

	return "fb.1." + strconv.FormatInt(at.UnixMilli(), 10) + "." + id
}

func parseConsent(value string) Consent {
	c := Consent{Decided: value != ""}
	for _, part := range strings.Split(value, ".") {
		switch part {
		case "analytics":
			c.Analytics = true
		case "marketing":
			c.Marketing = true
		}
	}

	return c
}
