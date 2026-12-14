package cms

import (
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"golang.org/x/net/html"

	"github.com/DiVotek/tbtop-cms/go/cms/richtext"
)

/* The checks an API write body goes through, with Laravel's messages: the
common fields (translations, the images), the type's own under fields, the
restricted HTML of a richtext, and the keys the API does not take. */

// apiErrors are field errors by input path, in the order they were found.
type apiErrors struct {
	keys     []string
	messages map[string][]string
}

func (e *apiErrors) add(key, message string) {
	if e.messages == nil {
		e.messages = map[string][]string{}
	}
	if _, ok := e.messages[key]; !ok {
		e.keys = append(e.keys, key)
	}
	e.messages[key] = append(e.messages[key], message)
}

func (e *apiErrors) empty() bool { return len(e.keys) == 0 }

// body is Laravel's 422 body: the first message (and how many more), then
// every error.
func (e *apiErrors) body() *Object {
	errors := &Object{}
	first, total := "", 0
	for _, key := range e.keys {
		errors.Set(key, e.messages[key])
		for _, m := range e.messages[key] {
			if total == 0 {
				first = m
			}
			total++
		}
	}
	message := first
	switch more := total - 1; {
	case more == 1:
		message += " (and 1 more error)"
	case more > 1:
		message += fmt.Sprintf(" (and %d more errors)", more)
	}

	return Obj("message", message, "errors", errors)
}

// attribute is how Laravel names an attribute in a message: parent_id → parent id.
func attribute(key string) string { return strings.ReplaceAll(key, "_", " ") }

func msgRequired(key string) string { return fmt.Sprintf("The %s field is required.", attribute(key)) }
func msgNotArray(key string) string {
	return fmt.Sprintf("The %s field must be an array.", attribute(key))
}
func msgNotInteger(key string) string {
	return fmt.Sprintf("The %s field must be an integer.", attribute(key))
}
func msgNotString(key string) string {
	return fmt.Sprintf("The %s field must be a string.", attribute(key))
}
func msgNotDate(key string) string {
	return fmt.Sprintf("The %s field must be a valid date.", attribute(key))
}
func msgInvalid(key string) string { return fmt.Sprintf("The selected %s is invalid.", attribute(key)) }
func msgMax(key string, max int) string {
	return fmt.Sprintf("The %s field must not be greater than %d characters.", attribute(key), max)
}

// isMissing is Laravel's required failing: absent, null, a blank string or
// an empty list or object.
func isMissing(value any, present bool) bool {
	if !present {
		return true
	}
	switch v := value.(type) {
	case nil:
		return true
	case string:
		return strings.TrimSpace(v) == ""
	case []any:
		return len(v) == 0
	case map[string]any:
		return len(v) == 0
	}

	return false
}

// asInteger is an integer, or a string of digits (the form a query string sends).
func asInteger(value any) (int64, bool) {
	if f, ok := value.(float64); ok && math.Abs(f) >= 1<<53 {
		return 0, false
	}

	return intValue(value)
}

// isArrayOf is an object whose keys are all among allowed (Laravel's
// array:a,b); a list counts as an array only when it is empty.
func isArrayOf(value any, allowed []string) bool {
	switch v := value.(type) {
	case map[string]any:
		for k := range v {
			if !slices.Contains(allowed, k) {
				return false
			}
		}

		return true
	case []any:
		return len(v) == 0
	}

	return false
}

// fitsArrayOf is isArrayOf that, on a miss, says why: an object with keys
// outside allowed gets one error per unknown key naming the allowed ones (an
// agent can fix that), anything else the plain Laravel array message.
func fitsArrayOf(errs *apiErrors, key string, value any, allowed []string) bool {
	if isArrayOf(value, allowed) {
		return true
	}
	if m, ok := value.(map[string]any); ok {
		known := "none"
		if len(allowed) > 0 {
			known = strings.Join(allowed, ", ")
		}
		for _, k := range sortedKeys(m) {
			if !slices.Contains(allowed, k) {
				errs.add(key+"."+k, fmt.Sprintf("%s has no key [%s]; it takes: %s.", key, k, known))
			}
		}

		return false
	}
	errs.add(key, msgNotArray(key))

	return false
}

// isMediaValue is a media id, or {url, alt, name} to import.
func isMediaValue(value any) bool {
	_, isID := asInteger(value)

	return isID || isMediaURL(value)
}

// isNullish is null or "" (Laravel's nullable passes both).
func isNullish(value any) bool { return value == nil || value == "" }

// unknownKeys: a body key the API does not write is a 422, not silently dropped.
func unknownKeys(input map[string]any, accepted []string, errs *apiErrors) {
	for _, key := range sortedKeys(input) {
		if !slices.Contains(accepted, key) {
			errs.add(key, "The API does not accept "+key+".")
		}
	}
}

// pageRules are what a page write is checked against.
type pageRules struct {
	locales    apiLocales
	typeFields apiTypeFields
	isCreate   bool
	// noSlug: home and the error pages have no slug to change (another
	// system page's slug changes like any page's, the old path redirected).
	noSlug bool
}

func (r pageRules) check(input map[string]any, errs *apiErrors) {
	r.translations(input, errs)
	for _, key := range []string{"image", "og_image"} {
		if v, ok := input[key]; ok && !isNullish(v) && !isMediaValue(v) {
			errs.add(key, msgNotInteger(key))
		}
	}
	if v, ok := input["external_id"]; ok && v != nil {
		text, isString := v.(string)
		switch {
		case !isString:
			errs.add("external_id", msgNotString("external_id"))
		case strings.TrimSpace(text) == "":
			errs.add("external_id", msgRequired("external_id"))
		case utf8.RuneCountInString(text) > 191:
			errs.add("external_id", msgMax("external_id", 191))
		}
	}
	r.fields(input, errs)
}

func (r pageRules) translations(input map[string]any, errs *apiErrors) {
	translations, present := input["translations"]
	if r.isCreate && isMissing(translations, present) {
		errs.add("translations", msgRequired("translations"))
	} else if present {
		fitsArrayOf(errs, "translations", translations, r.locales.writable)
	}
	byLocale := asMap(translations)
	textKeys, seoKeys := translationKeys(), seoKeys()
	for _, locale := range r.locales.writable {
		base := "translations." + locale
		texts, hasTexts := byLocale[locale]
		if hasTexts && !isNullish(texts) {
			fitsArrayOf(errs, base, texts, textKeys)
		}
		textMap := asMap(texts)
		if seo, ok := textMap["seo"]; ok && !isNullish(seo) {
			fitsArrayOf(errs, base+".seo", seo, seoKeys)
		}
		for _, field := range commonFields {
			if field.translatable {
				r.translation(field, base, locale, textMap, errs)
			}
		}
	}
}

func (r pageRules) translation(field commonField, base, locale string, texts map[string]any, errs *apiErrors) {
	key := base + "." + field.key
	var value any
	var present bool
	if group, inner, nested := strings.Cut(field.key, "."); nested {
		value, present = asMap(texts[group])[inner]
	} else {
		value, present = texts[field.key]
	}
	isDefault := locale == r.locales.def
	must := field.key == requiredText &&
		((r.isCreate && isDefault) || (present && (isDefault || slices.Contains(r.locales.active, locale))))
	if must && isMissing(value, present) {
		errs.add(key, msgRequired(key))

		return
	}
	if !present || isNullish(value) {
		return
	}
	text, ok := value.(string)
	if !ok {
		errs.add(key, msgNotString(key))

		return
	}
	if field.max > 0 && utf8.RuneCountInString(text) > field.max {
		errs.add(key, msgMax(key, field.max))
	}
	if field.key == "seo.canonical" && !isWebURL(text) {
		errs.add(key, fmt.Sprintf("The %s field must be a valid URL.", key))
	}
	if field.kind == "richtext" {
		for _, m := range restrictedHTML(text) {
			errs.add(key, m)
		}
	}
	if field.key == "slug" && r.noSlug && strings.TrimSpace(text) != "" {
		errs.add(key, "Home and the error pages have no slug to change.")
	}
}

func (r pageRules) fields(input map[string]any, errs *apiErrors) {
	fields, present := input["fields"]
	known := r.typeFields.keys()
	if present {
		obj, isObj := fields.(map[string]any)
		fits := isArrayOf(fields, known)
		if isObj && len(known) == 0 {
			fits = len(obj) == 0
		}
		switch {
		case fits:
		case len(known) == 0 && isObj:
			errs.add("fields", "The fields field must contain 0 items: this page type has no fields of its own.")
		default:
			fitsArrayOf(errs, "fields", fields, known)
		}
	}
	values := asMap(fields)
	for _, f := range r.typeFields {
		key := "fields." + f.key
		value, has := values[f.key]
		if f.required && (r.isCreate || has) && isMissing(value, has) {
			errs.add(key, msgRequired(key))

			continue
		}
		if has {
			r.fieldValue(f, key, value, errs)
		}
	}
}

func (r pageRules) fieldValue(f apiField, key string, value any, errs *apiErrors) {
	// null is no value in every locale; a required field was refused before.
	if value == nil {
		return
	}
	if !f.translatable {
		shapeOf(f, key, value, errs)

		return
	}
	if !fitsArrayOf(errs, key, value, r.locales.writable) {
		return
	}
	m := asMap(value)
	for _, locale := range sortedKeys(m) {
		shapeOf(f, key+"."+locale, m[locale], errs)
	}
}

// shapeOf checks the value's shape for its kind: strings, a select's
// options, media ids, the restricted HTML of a richtext, a repeater's rows.
func shapeOf(f apiField, key string, value any, errs *apiErrors) {
	if value == nil {
		return
	}
	each := func(check func(item any) string) {
		list, ok := value.([]any)
		if !ok {
			errs.add(key, msgNotArray(key))

			return
		}
		for i, item := range list {
			if m := check(item); m != "" {
				errs.add(fmt.Sprintf("%s.%d", key, i), m)
			}
		}
	}
	// oneOrEach checks the value, or each item of a multiple field's list.
	oneOrEach := func(valid func(item any) bool, message string) {
		if !f.multiple {
			if !valid(value) {
				errs.add(key, message)
			}

			return
		}
		each(func(item any) string {
			if !valid(item) {
				return message
			}

			return ""
		})
	}
	inOptions := func(v any) bool {
		if f.options == nil {
			return true
		}
		text, _ := PHPString(v)

		return slices.ContainsFunc(f.options, func(o apiOption) bool { return o.value == text })
	}
	switch f.kind {
	case "text", "textarea":
		if _, ok := value.(string); !ok {
			errs.add(key, msgNotString(key))
		}
	case "richtext":
		text, ok := value.(string)
		if !ok {
			errs.add(key, msgNotString(key))

			return
		}
		for _, m := range restrictedHTML(text) {
			errs.add(key, m)
		}
	case "tags":
		each(func(item any) string {
			if _, ok := item.(string); !ok {
				return msgNotString(key)
			}

			return ""
		})
	case "select":
		oneOrEach(inOptions, msgInvalid(key))
	case "media":
		oneOrEach(isMediaValue, msgNotInteger(key))
	case "ref":
		refShape(f, key, value, errs)
	case "repeater":
		rows, ok := value.([]any)
		if !ok {
			errs.add(key, msgNotArray(key))

			return
		}
		names := make([]string, len(f.children))
		for i, c := range f.children {
			names[i] = c.key
		}
		for i, row := range rows {
			rowKey := fmt.Sprintf("%s.%d", key, i)
			if !fitsArrayOf(errs, rowKey, row, names) {
				continue
			}
			for _, child := range f.children {
				if v, ok := asMap(row)[child.key]; ok {
					childShape(child, rowKey+"."+child.key, v, errs)
				}
			}
		}
	}
}

// refShape checks a pages field's value: a list of page ids or
// {"external_id": …} refs, at most its PagesMax. Whether the pages exist is
// [apiCall.resolvePageRefs]'s.
func refShape(f apiField, key string, value any, errs *apiErrors) {
	list, ok := value.([]any)
	if !ok {
		errs.add(key, msgNotArray(key))

		return
	}
	if f.maxItems > 0 && len(list) > f.maxItems {
		errs.add(key, fmt.Sprintf("The %s field must not have more than %d items.", attribute(key), f.maxItems))
	}
	for i, item := range list {
		if _, isRef := pageRefOf(item); !isRef {
			errs.add(fmt.Sprintf("%s.%d", key, i), fmt.Sprintf(`The %s.%d field must be a page id or {"external_id": …}.`, attribute(key), i))
		}
	}
}

// pageRef is one item of a pages field as the API takes it.
type pageRef struct {
	id         int64
	externalID string
}

func pageRefOf(item any) (pageRef, bool) {
	if id, ok := positiveID(item); ok {
		return pageRef{id: id}, true
	}
	m, isMap := item.(map[string]any)
	text, isText := m["external_id"].(string)
	if !isMap || len(m) != 1 || !isText || strings.TrimSpace(text) == "" {
		return pageRef{}, false
	}

	return pageRef{externalID: text}, true
}

// childShape checks a repeater row's value: per locale for a translatable
// row field.
func childShape(f apiField, key string, value any, errs *apiErrors) {
	if locales, ok := value.(map[string]any); f.translatable && ok && !isMediaURL(value) {
		for _, locale := range sortedKeys(locales) {
			shapeOf(f, key+"."+locale, locales[locale], errs)
		}

		return
	}
	shapeOf(f, key, value, errs)
}

// isWebURL is Laravel's url:http,https.
func isWebURL(text string) bool {
	scheme, rest, ok := strings.Cut(text, "://")
	if !ok {
		return false
	}
	host := rest
	if i := strings.IndexAny(rest, "/?#"); i >= 0 {
		host = rest[:i]
	}
	scheme = strings.ToLower(scheme)

	return (scheme == "http" || scheme == "https") && host != "" && !strings.ContainsAny(text, " \t\r\n")
}

// HTMLTags are the tags a richtext value sent to the API may use. An img
// is a media library picture: data-media-id names the item, alt is kept.
var HTMLTags = []string{"p", "br", "h2", "h3", "h4", "ul", "ol", "li", "strong", "em", "b", "i", "s", "u", "code", "pre", "a", "blockquote", "figure", "img"}

// imgAttributes are what an img may carry; only data-media-id and alt are
// read, the rest is what the API itself writes.
var imgAttributes = []string{"data-media-id", "alt", "src", "srcset", "width", "height", "loading", "decoding"}

// restrictedHTML is what is wrong with a richtext value: tags outside
// HTMLTags, any attribute but a link's href, a link off the allowed schemes,
// head elements. Refused rather than dropped, so the caller learns its
// markup would not survive.
func restrictedHTML(text string) []string {
	if strings.TrimSpace(text) == "" {
		return nil
	}
	frag := richtext.Parse(text)
	if frag.HasHead {
		return []string{"The HTML must be body content only: no title, meta, style or other head elements."}
	}
	var tags, attributes, links, pictures []string
	var walk func(nodes []*html.Node)
	walk = func(nodes []*html.Node) {
		for _, n := range nodes {
			if n.Type != html.ElementNode {
				continue
			}
			if !slices.Contains(HTMLTags, n.Data) {
				tags = appendUnique(tags, n.Data)
			}
			href := ""
			for _, a := range n.Attr {
				if n.Data == "a" && a.Key == "href" {
					href = a.Val

					continue
				}
				if n.Data == "img" && slices.Contains(imgAttributes, a.Key) {
					continue
				}
				attributes = appendUnique(attributes, n.Data+"["+a.Key+"]")
			}
			if n.Data == "a" && !allowedHref(href) {
				links = appendUnique(links, href)
			}
			if n.Data == "img" && !namesMedia(n) {
				pictures = appendUnique(pictures, "<img src=\""+imgSrc(n)+"\">")
			}
			var kids []*html.Node
			for c := n.FirstChild; c != nil; c = c.NextSibling {
				kids = append(kids, c)
			}
			walk(kids)
		}
	}
	walk(frag.Body)
	var out []string
	if len(tags) > 0 {
		out = append(out, fmt.Sprintf("The HTML may use only %s; found: %s.", strings.Join(HTMLTags, ", "), strings.Join(tags, ", ")))
	}
	if len(attributes) > 0 {
		out = append(out, "The HTML may carry no attributes but a link's href and an img's data-media-id and alt; found: "+strings.Join(attributes, ", ")+".")
	}
	if len(pictures) > 0 {
		out = append(out, "An img must name its media library item in data-media-id (upload the file to the media library first); found: "+strings.Join(pictures, ", ")+".")
	}
	if len(links) > 0 {
		out = append(out, "A link may point only to an http, https, mailto or tel URL or a path on the site; found: "+strings.Join(links, ", ")+".")
	}

	return out
}

// allowedHref is the renderer's scheme check plus no protocol-relative URL
// (//host, /\host).
func allowedHref(href string) bool {
	normalized := strings.Map(func(r rune) rune {
		if r == '\t' || r == '\r' || r == '\n' {
			return -1
		}

		return r
	}, href)
	normalized = strings.TrimFunc(normalized, func(r rune) bool { return r <= ' ' })
	if strings.HasPrefix(normalized, "//") || strings.HasPrefix(normalized, `/\`) || strings.HasPrefix(normalized, `\`) {
		return false
	}

	return richtext.SafeURL(href)
}

// namesMedia is an img whose data-media-id is a positive integer.
func namesMedia(n *html.Node) bool {
	for _, a := range n.Attr {
		if a.Key == "data-media-id" {
			id, err := strconv.ParseInt(strings.TrimSpace(a.Val), 10, 64)

			return err == nil && id > 0
		}
	}

	return false
}

func imgSrc(n *html.Node) string {
	for _, a := range n.Attr {
		if a.Key == "src" {
			return a.Val
		}
	}

	return ""
}
