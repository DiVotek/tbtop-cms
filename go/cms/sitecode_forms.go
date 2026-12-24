package cms

import (
	"context"
	"encoding/json"
	"fmt"
	"net/mail"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/DiVotek/tbtop-cms/go/cms/lang"
	"github.com/MoeForge/moejs"
	"go.laravel.com/db"
	"go.laravel.com/queue"
	"go.laravel.com/web"
)

/* Forms of site files: forms/{name}.tsx exports fields, the cms checks a
submission against them and keeps it in the inbox as the form blocks' are
(kind "site:{name}", the block id is the name), with the same notifications.
submitForm in @site/actions sends one; in a draft preview it only checks. */

// siteFormPrefix starts the inbox kind of a site form's submissions.
const siteFormPrefix = "site:"

// siteFormField is one field of a site form, as forms/{name}.tsx exports it.
type siteFormField struct {
	Name     string           `json:"name"`
	Label    any              `json:"label"`
	Type     string           `json:"type"`
	Required bool             `json:"required"`
	Options  []siteFormOption `json:"options"`
	Min      *float64         `json:"min"`
	Max      *float64         `json:"max"`
	Messages map[string]any   `json:"messages"`
	labels   map[string]string
}

type siteFormOption struct {
	Value string `json:"value"`
	Label any    `json:"label"`
}

// UnmarshalJSON takes an option as "value" or {value, label}.
func (o *siteFormOption) UnmarshalJSON(raw []byte) error {
	var s string
	if json.Unmarshal(raw, &s) == nil {
		o.Value, o.Label = s, s

		return nil
	}
	type plain siteFormOption

	return json.Unmarshal(raw, (*plain)(o))
}

var (
	siteFormTypes = []string{"text", "email", "tel", "textarea", "date", "time", "number", "select", "checkbox"}
	siteFormName  = regexp.MustCompile(`^[a-z][a-z0-9_]{0,39}$`)
	siteFormPath  = regexp.MustCompile(`^forms/([a-z][a-z0-9-]{0,39})\.tsx$`)
	siteDate      = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}$`)
	siteTime      = regexp.MustCompile(`^([01]\d|2[0-3]):[0-5]\d$`)
	siteTel       = regexp.MustCompile(`^\+?[0-9 ()-]{5,20}$`)
)

// siteFormCall reads a form module's fields export.
const siteFormCall = `JSON.stringify(__mod.fields ?? null)`

var siteFormScript = sync.OnceValues(func() (*moejs.Script, error) { return moejs.CompileScript("form.js", siteFormCall) })

// siteForm is the fields of forms/{name}.tsx in v, checked.
func (c *CMS) siteForm(ctx context.Context, v *siteView, name string) ([]siteFormField, error) {
	path := "forms/" + name + ".tsx"
	if _, ok := v.files[path]; !ok {
		return nil, fmt.Errorf("no form %q: write %s", name, path)
	}
	linked, err := c.linkFile(v, path)
	if err != nil {
		return nil, err
	}
	b := linked.build
	b.dataOnce.Do(func() { b.dataScript, b.dataErr = moejs.CompileScript(moduleSrc(b.hash)+".server.js", b.server) })
	if b.dataErr != nil {
		return nil, b.dataErr
	}
	call, err := siteFormScript()
	if err != nil {
		return nil, err
	}
	rt := moejs.NewRuntime(moejs.Options{MemoryLimit: dataLimit.memory})
	var raw string
	err = runVM(ctx, rt, dataLimit, func() error {
		if _, err := rt.RunScript(b.dataScript); err != nil {
			return err
		}
		out, err := rt.RunScript(call)
		if err != nil {
			return err
		}
		got, err := rt.ToGo(out)
		raw, _ = got.(string)

		return err
	})
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	var fields []siteFormField
	if err := json.Unmarshal([]byte(raw), &fields); err != nil || raw == "null" {
		return nil, fmt.Errorf("%s: export const fields = [{ name, label, type, required?, options? }, …]", path)
	}

	return fields, checkSiteFormFields(path, fields)
}

func checkSiteFormFields(path string, fields []siteFormField) error {
	if len(fields) == 0 || len(fields) > 30 {
		return fmt.Errorf("%s: a form has 1 to 30 fields", path)
	}
	seen := map[string]bool{}
	for i := range fields {
		f := &fields[i]
		switch {
		case !siteFormName.MatchString(f.Name):
			return fmt.Errorf("%s: field %d: name is lowercase letters, digits and _ (%q)", path, i+1, f.Name)
		case seen[f.Name]:
			return fmt.Errorf("%s: two fields are named %q", path, f.Name)
		case !slices.Contains(siteFormTypes, f.Type):
			return fmt.Errorf("%s: %s: type is one of %s", path, f.Name, strings.Join(siteFormTypes, ", "))
		case f.Type == "select" && len(f.Options) == 0:
			return fmt.Errorf("%s: %s: a select needs options", path, f.Name)
		}
		seen[f.Name] = true
		f.labels = textsOf(f.Label)
	}

	return nil
}

// textsOf is a label as "text" or {uk: "…", en: "…"}.
func textsOf(v any) map[string]string {
	out := map[string]string{}
	switch v := v.(type) {
	case string:
		out[""] = v
	case map[string]any:
		for k, s := range v {
			if s, ok := s.(string); ok {
				out[k] = s
			}
		}
	}

	return out
}

func (f siteFormField) label(locales Locales) string {
	for _, l := range []string{locales.Locale, locales.Fallback, ""} {
		if s := f.labels[l]; s != "" {
			return s
		}
	}

	return f.Name
}

// checkSiteForm is the values the fields take, in their order, or the
// errors by field in the page's language.
func (c *CMS) checkSiteForm(ctx context.Context, fields []siteFormField, values map[string]any, locale string) (*Object, map[string]string) {
	out, errs := &Object{}, map[string]string{}
	msg := func(key string, f siteFormField) string {
		own := textsOf(f.Messages[key])
		if key == "too_long" {
			own = textsOf(f.Messages["invalid"])
		}
		for _, l := range []string{locale, ""} {
			if s := own[l]; s != "" {
				return s
			}
		}
		for _, s := range own {
			return s
		}

		return lang.T(ctx, locale, "site_forms."+key)
	}
	for _, f := range fields {
		raw, sent := values[f.Name]
		if f.Type == "checkbox" {
			on, _ := raw.(bool)
			if f.Required && !on {
				errs[f.Name] = msg("required", f)
			}
			out.Set(f.Name, on)

			continue
		}
		text := strings.TrimSpace(fmt.Sprint(orBlank(raw, sent)))
		if text == "" {
			if f.Required {
				errs[f.Name] = msg("required", f)
			}

			continue
		}
		limit := 300
		if f.Type == "textarea" {
			limit = 5000
		}
		if len([]rune(text)) > limit {
			errs[f.Name] = msg("too_long", f)

			continue
		}
		var bad bool
		switch f.Type {
		case "email":
			// net/mail takes "anna@host"; a visitor's address has a dot in its domain.
			_, err := mail.ParseAddress(text)
			at := strings.LastIndex(text, "@")
			bad = err != nil || strings.ContainsAny(text, " <>") || at < 1 || !strings.Contains(text[at+1:], ".") || strings.HasSuffix(text, ".")
		case "tel":
			bad = !siteTel.MatchString(text)
		case "date":
			bad = !siteDate.MatchString(text)
		case "time":
			bad = !siteTime.MatchString(text)
		case "number":
			n, err := strconv.ParseFloat(text, 64)
			bad = err != nil || f.Min != nil && n < *f.Min || f.Max != nil && n > *f.Max
		case "select":
			bad = !slices.ContainsFunc(f.Options, func(o siteFormOption) bool { return o.Value == text })
		}
		if bad {
			errs[f.Name] = msg("invalid", f)

			continue
		}
		out.Set(f.Name, text)
	}

	return out, errs
}

func orBlank(v any, sent bool) any {
	if !sent || v == nil {
		return ""
	}

	return v
}

// siteFormInput is what submitForm posts.
type siteFormInput struct {
	Form   string         `json:"form"`
	Values map[string]any `json:"values"`
	// Page, Locale and Preview come from the page's ctx, not the component.
	Page    int64  `json:"page"`
	Locale  string `json:"locale"`
	Preview bool   `json:"preview"`
}

// SiteFormSent is submitForm's answer.
type SiteFormSent struct {
	OK      bool              `json:"ok"`
	Preview bool              `json:"preview,omitempty" desc:"A draft preview: checked, not kept."`
	Message string            `json:"message,omitempty"`
	Errors  map[string]string `json:"errors,omitempty" desc:"By field name, in the page's language."`
}

// submitSiteForm is the submitForm action.
func (c *CMS) submitSiteForm(r *web.Request, in siteFormInput) (SiteFormSent, error) {
	locales, err := c.submitLocales(r, in.Locale)
	if err != nil {
		return SiteFormSent{}, err
	}
	page, err := c.store.page(r, in.Page)
	if err != nil {
		return SiteFormSent{}, err
	}
	if page == nil || !in.Preview && !page.IsLive(now(r)) {
		return SiteFormSent{Message: lang.T(r, locales.Locale, "site_forms.no_page")}, nil
	}
	// A preview checks against the drafts, so a form not yet published can be tried.
	v, err := c.publishedSite(r)
	if in.Preview {
		var rows map[string]SiteFileRow
		if rows, err = siteDrafts(r); err == nil {
			v = newSiteView(draftSources(rows))
		}
	}
	if err != nil {
		return SiteFormSent{}, err
	}
	if v == nil || !siteFormPath.MatchString("forms/"+in.Form+".tsx") {
		return SiteFormSent{Message: fmt.Sprintf("No form %q.", in.Form)}, nil
	}
	if _, ok := v.files["forms/"+in.Form+".tsx"]; !ok {
		return SiteFormSent{Message: fmt.Sprintf("No form %q.", in.Form)}, nil
	}
	fields, err := c.siteForm(r, v, in.Form)
	if err != nil {
		return SiteFormSent{}, err
	}
	values, errs := c.checkSiteForm(r, fields, in.Values, locales.Locale)
	if len(errs) > 0 {
		return SiteFormSent{Message: lang.T(r, locales.Locale, "site_forms.check"), Errors: errs}, nil
	}
	if in.Preview {
		return SiteFormSent{OK: true, Preview: true}, nil
	}
	sc := &SubmitContext{Context: r, Request: r, Locale: locales.Locale, DefaultLocale: locales.Fallback, Page: page,
		c: c, blockID: in.Form, kind: siteFormPrefix + in.Form}
	if _, err := sc.Save(values); err != nil {
		return SiteFormSent{}, err
	}
	if sc.savedID > 0 {
		if err := c.store.updateSubmissions(r, []int64{sc.savedID}, db.Values{"handled_at": now(r)}); err != nil {
			return SiteFormSent{}, err
		}
		if _, err := queue.Dispatch(r, DeliverSubmission{ID: sc.savedID}); err != nil {
			report(r, err, "queueing a submission's notifications", "cms.submission", sc.savedID)
		}
	}
	c.trackLead(r, sc)

	return SiteFormSent{OK: true}, nil
}

// siteFormLabels are a site form's field labels for the inbox and the
// notifications, from the published release.
func (c *CMS) siteFormLabels(ctx context.Context, name, locale string) ([]FieldLabel, error) {
	v, err := c.publishedSite(ctx)
	if err != nil || v == nil {
		return nil, err
	}
	fields, err := c.siteForm(ctx, v, name)
	if err != nil {
		return nil, nil
	}
	out := make([]FieldLabel, len(fields))
	for i, f := range fields {
		out[i] = FieldLabel{Name: f.Name, Label: f.label(Locales{Locale: locale})}
	}

	return out, nil
}
