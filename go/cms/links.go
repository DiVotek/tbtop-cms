package cms

import (
	"regexp"
	"strings"
	"unicode"

	"github.com/DiVotek/tbtop/packages/go/admin"
)

// Link is the link field type: one target (a page, a URL, an email, a phone)
// and an optional per-locale text. Its prop is {href, type, label}, or null
// when the target is malformed, unpublished or has no URL in the locale. Not
// translatable: it stores one target for every locale, and the page path is
// localized when the page renders. A port of PHP Link + LinkResolver.
//
//	cms.Field[cms.Link](s, "cta").Label("Button")
type Link struct{}

// Kind implements [FieldType].
func (Link) Kind() string { return "link" }

// Field implements [FieldType].
func (Link) Field(_ *admin.S, name string) *admin.CustomField {
	return admin.NewCustomField("link", name)
}

// Resolve implements [FieldType].
func (Link) Resolve(rc *ResolveContext, v Value, _ admin.Field) (*LinkProp, error) {
	link, ok := ParseLink(v.Raw())
	if !ok {
		return nil, nil
	}
	prop, ok := rc.ResolveLink(link)
	if !ok {
		return nil, nil
	}

	return &prop, nil
}

// LinkValue is a stored link: {type, page, anchor, value, label} as the
// editor stores it.
type LinkValue struct {
	Type   string
	Page   string
	Value  string
	Anchor string
	// Labels are locale → text; a plain string is stored under "*".
	Labels map[string]string
	// labelOrder keeps the stored order for the "first one" fallback.
	labelOrder []string
}

// LinkProp is a resolved link, what the site renders.
type LinkProp struct {
	Href  string `json:"href"`
	Type  string `json:"type"`
	Label string `json:"label"`
}

// ParseLink reads a stored link: the page id as a number or a string, the
// label as a string or a locale map; extra keys are ignored.
func ParseLink(raw any) (LinkValue, bool) {
	m, ok := raw.(map[string]any)
	if !ok {
		return LinkValue{}, false
	}
	kind, _ := m["type"].(string)
	switch kind {
	case "page", "external", "email", "phone":
	default:
		return LinkValue{}, false
	}
	link := LinkValue{Type: kind}
	if kind == "page" {
		link.Page = linkScalar(m["page"])
		link.Anchor = linkScalar(m["anchor"])
	} else {
		link.Value = linkScalar(m["value"])
	}
	if one := linkScalar(m["label"]); one != "" {
		link.Labels = map[string]string{"*": one}
		link.labelOrder = []string{"*"}
	} else if labels, ok := m["label"].(map[string]any); ok {
		for _, locale := range sortedKeys(labels) {
			if text := linkScalar(labels[locale]); text != "" {
				if link.Labels == nil {
					link.Labels = map[string]string{}
				}
				link.Labels[locale] = text
				link.labelOrder = append(link.labelOrder, locale)
			}
		}
	}

	return link, true
}

// linkScalar is a trimmed non-empty string, or an integer as text.
func linkScalar(raw any) string {
	switch v := raw.(type) {
	case float64:
		if v == float64(int64(v)) {
			return formatNumber(v)
		}
	case string:
		return strings.TrimSpace(v)
	}

	return ""
}

// Label is the authored text: the locale, the fallback, "*", then the first stored.
func (l LinkValue) Label(locale, fallback string) (string, bool) {
	for _, key := range []string{locale, fallback, "*"} {
		if s, ok := l.Labels[key]; ok {
			return s, true
		}
	}
	if len(l.labelOrder) > 0 {
		return l.Labels[l.labelOrder[0]], true
	}

	return "", false
}

// WellFormed is checked at render too: block data can be imported or
// hand-edited, and an external value is emitted as the href verbatim.
func (l LinkValue) WellFormed() bool {
	switch l.Type {
	case "page":
		return l.pageWellFormed()
	case "external":
		return l.Value != "" && externalIsValid(l.Value)
	case "email":
		return l.Value != "" && emailIsValid(l.Value)
	case "phone":
		return l.Value != "" && phoneIsValid(l.Value)
	}

	return false
}

// PageID is the linked page's id.
func (l LinkValue) PageID() (int64, bool) { return positiveID(l.Page) }

// TelNumber is + and the digits of a phone value.
func (l LinkValue) TelNumber() string {
	var digits strings.Builder
	for _, r := range l.Value {
		if r >= '0' && r <= '9' {
			digits.WriteRune(r)
		}
	}
	if strings.HasPrefix(strings.TrimSpace(l.Value), "+") {
		return "+" + digits.String()
	}

	return digits.String()
}

func (l LinkValue) pageWellFormed() bool {
	if l.Page == "" {
		return false
	}
	for _, r := range l.Page {
		if r < '0' || r > '9' {
			return false
		}
	}
	if l.Anchor == "" {
		return true
	}
	for _, r := range l.Anchor {
		if !(r < 128 && (unicode.IsLetter(r) || unicode.IsDigit(r)) || r == '_' || r == '-') {
			return false
		}
	}

	return true
}

// linkSchemes are the schemes an external link may use besides http(s).
var linkSchemes = []string{"viber", "tg", "whatsapp", "skype", "sms"}

// externalIsValid: an absolute http(s) URL with a host, or one of linkSchemes
// (PHP FILTER_VALIDATE_URL, approximated: no whitespace, a non-empty host).
func externalIsValid(value string) bool {
	if strings.IndexFunc(value, unicode.IsSpace) >= 0 {
		return false
	}
	lower := strings.ToLower(value)
	for _, prefix := range []string{"http://", "https://"} {
		if rest, ok := strings.CutPrefix(lower, prefix); ok {
			host := rest
			if i := strings.IndexAny(rest, "/?#"); i >= 0 {
				host = rest[:i]
			}

			return host != ""
		}
	}
	for _, scheme := range linkSchemes {
		if rest, ok := strings.CutPrefix(lower, scheme+":"); ok && strings.TrimLeft(rest, "/") != "" {
			return true
		}
	}

	return false
}

// emailIsValid: one @, a local part and a dotted domain (PHP
// FILTER_VALIDATE_EMAIL, approximated).
func emailIsValid(value string) bool {
	local, domain, ok := strings.Cut(value, "@")

	return ok && local != "" && !strings.Contains(domain, "@") && strings.Contains(domain, ".") &&
		!strings.HasPrefix(domain, ".") && !strings.HasSuffix(domain, ".") &&
		strings.IndexFunc(value, unicode.IsSpace) < 0
}

// phoneIsValid: 5–40 of + (leading), digits, spaces, () and -, with 6–20 digits.
func phoneIsValid(value string) bool {
	body := strings.TrimPrefix(value, "+")
	if len(value) < 5 || len(value) > 40 {
		return false
	}
	digits := 0
	for _, r := range body {
		switch {
		case r >= '0' && r <= '9':
			digits++
		case strings.ContainsRune(" ()-", r):
		default:
			return false
		}
	}

	return digits >= 6 && digits <= 20
}

// LinkOf is ResolveLink of a raw stored value; nil when it is not a link or
// does not resolve.
func (rc *ResolveContext) LinkOf(value any) *LinkProp {
	link, ok := ParseLink(value)
	if !ok {
		return nil
	}
	prop, ok := rc.ResolveLink(link)
	if !ok {
		return nil
	}

	return &prop
}

// ResolveLink is the link's {href, type, label}; false when it is
// malformed, its page is not live or has no path in this locale, or it has
// nothing to show as text.
func (rc *ResolveContext) ResolveLink(link LinkValue) (LinkProp, bool) {
	if !link.WellFormed() {
		return LinkProp{}, false
	}
	var href string
	var page *PageRow
	switch link.Type {
	case "page":
		id, _ := link.PageID()
		page = rc.LivePage(id)
		url, ok := rc.PageURL(id)
		if page == nil || !ok {
			return LinkProp{}, false
		}
		href = url
		if link.Anchor != "" {
			href += "#" + link.Anchor
		}
	case "external":
		href = link.Value
	case "email":
		href = "mailto:" + link.Value
	case "phone":
		href = "tel:" + link.TelNumber()
	}
	label, ok := link.Label(rc.Locales.Locale, rc.Locales.Fallback)
	if !ok && page != nil {
		label = pageName(page, rc.Locales.Locale, rc.Locales.Fallback)
		ok = label != ""
	}
	if !ok && link.Value != "" {
		label, ok = link.Value, true
	}
	if !ok {
		return LinkProp{}, false
	}

	return LinkProp{Href: href, Type: link.Type, Label: label}, true
}

// pageName is the page name in the locale, the fallback, else the first
// non-blank one.
func pageName(page *PageRow, locale, fallback string) string {
	names := page.Translations("name")
	for _, l := range []string{locale, fallback} {
		if s := asString(names[l]); strings.TrimSpace(s) != "" {
			return s
		}
	}

	return page.NameIn("")
}

// SafeHrefRule is the validation rule name of a link a visitor clicks.
const SafeHrefRule = "safe_href"

var (
	hrefScheme      = regexp.MustCompile(`(?i)^([a-z][a-z0-9+.\-]*):`)
	externalSchemes = regexp.MustCompile(`(?i)^(?:viber|tg|whatsapp|skype|sms):(?://)?\S+$`)
)

// SafeHref reports whether href is safe to put in a link: relative, or an
// http, https, mailto or tel URL, or a messenger scheme (viber, tg,
// whatsapp, skype, sms). Parsed as a browser does: leading controls and
// spaces dropped, tabs and newlines removed (PHP SafeHref::passes).
func SafeHref(href string) bool {
	parsed := strings.TrimLeftFunc(href, func(r rune) bool { return r <= 0x20 })
	parsed = strings.NewReplacer("\t", "", "\n", "", "\r", "").Replace(parsed)
	m := hrefScheme.FindStringSubmatch(parsed)
	if m == nil {
		return true
	}
	switch strings.ToLower(m[1]) {
	case "http", "https", "mailto", "tel":
		return true
	}

	return externalSchemes.MatchString(parsed)
}
