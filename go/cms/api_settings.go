package cms

import (
	"maps"
	"slices"
	"strings"

	"github.com/DiVotek/tbtop/packages/go/admin"
)

/* Settings in the API: every settings page (site, seo, notifications, each
host SettingsGroup) by its key. A read gives the fields in one line each and
the values the page shows; a write names only the fields it changes, runs the
page's own rules over the result and saves through the page's own form (a
secret sealed, the audit entry written). A secret reads as whether it is set,
and a null or "" clears it. */

// settingsGroups is GET /settings: each group's key and label.
func (a *apiCall) settingsGroups() (apiAnswer, error) {
	specs, err := a.c.settingsSpecs(a.s(), a.adminCtx())
	if err != nil {
		return apiAnswer{}, err
	}
	data := make([]any, len(specs))
	for i, spec := range specs {
		data[i] = Obj("key", spec.key, "label", spec.label)
	}

	return apiJSON(200, Obj("data", data)), nil
}

// adminCtx is the ctx a.s() builds in.
func (a *apiCall) adminCtx() *admin.Ctx { return a.s().Ctx() }

// settingsSpec is the group the route names, or a 404 answer.
func (a *apiCall) settingsSpec() (*settingsSpec, *apiAnswer, error) {
	s := a.s()
	specs, err := a.c.settingsSpecs(s, s.Ctx())
	if err != nil {
		return nil, nil, err
	}
	key := a.param("group")
	for i := range specs {
		if specs[i].key == key {
			return &specs[i], nil, nil
		}
	}
	keys := make([]string, len(specs))
	for i, spec := range specs {
		keys[i] = spec.key
	}
	answer := apiMessage(404, "No settings group ["+key+"]; there are: "+strings.Join(keys, ", ")+".")

	return nil, &answer, nil
}

// apiFields are the group's saved fields as the API describes them.
func (spec settingsSpec) apiFields(ctx *admin.Ctx) apiTypeFields {
	return formAPIFields(ctx, []admin.Node{spec.body}, func(name string) bool {
		return slices.ContainsFunc(spec.form.fields, func(p [2]string) bool { return p[0] == name })
	}, spec.form.secrets)
}

// settingsValues are what the page shows, as the API gives values.
func (a *apiCall) settingsValues(spec *settingsSpec, fs apiTypeFields) (map[string]any, error) {
	stored, err := a.c.store.settingsMap(a)
	if err != nil {
		return nil, err
	}
	record := spec.form.record(stored)
	for _, name := range spec.form.secrets {
		record[name] = !isNullish(record[name])
	}
	out := map[string]any{}
	for _, f := range fs {
		if v, ok := record[f.key]; ok {
			out[f.key] = mapLocales(f, v, toWire)
		} else {
			out[f.key] = nil
		}
	}

	return out, nil
}

func (a *apiCall) settingsAnswer(spec *settingsSpec, fs apiTypeFields, withFields bool) (apiAnswer, error) {
	values, err := a.settingsValues(spec, fs)
	if err != nil {
		return apiAnswer{}, err
	}
	out := Obj("key", spec.key, "label", spec.label)
	if withFields {
		out.Set("fields", briefFields(fs, ""))
	}
	out.Set("values", values)

	return apiJSON(200, out), nil
}

// settings is GET /settings/{group}: its fields and values.
func (a *apiCall) settings() (apiAnswer, error) {
	spec, missing, err := a.settingsSpec()
	if missing != nil || err != nil {
		return deref(missing), err
	}

	return a.settingsAnswer(spec, spec.apiFields(a.adminCtx()), true)
}

// saveSettings is PATCH /settings/{group} with {values}: only the keys sent change.
func (a *apiCall) saveSettings() (apiAnswer, error) {
	spec, missing, err := a.settingsSpec()
	if missing != nil || err != nil {
		return deref(missing), err
	}
	ctx := a.adminCtx()
	fs := spec.apiFields(ctx)
	errs := &apiErrors{}
	sent, present := a.input["values"]
	if !present || isNullish(sent) {
		errs.add("values", msgRequired("values"))

		return apiInvalid(errs), nil
	}
	if !fitsArrayOf(errs, "values", sent, fs.keys()) {
		return apiInvalid(errs), nil
	}
	values, err := a.formValues(fs, a.defaultLocaleStrings(fs, sent.(map[string]any)), "values", errs)
	if err != nil || !errs.empty() {
		return apiInvalid(errs), err
	}
	if err := a.checkSettings(spec, values, errs); err != nil || !errs.empty() {
		return apiInvalid(errs), err
	}
	if err := spec.form.save(a, values); err != nil {
		return apiAnswer{}, err
	}

	return a.settingsAnswer(spec, fs, false)
}

// defaultLocaleStrings: a string sent for a translatable setting is the
// default locale's, as a string stored before the field turned translatable
// (site_name) reads, so a seeder that writes one keeps working.
func (a *apiCall) defaultLocaleStrings(fs apiTypeFields, sent map[string]any) map[string]any {
	out := make(map[string]any, len(sent))
	for key, v := range sent {
		if f, ok := fs.get(key); ok && f.translatable {
			if s, isString := v.(string); isString {
				v = map[string]any{a.locales.def: s}
			}
		}
		out[key] = v
	}

	return out
}

// checkSettings runs the page's rules over the saved record with values
// laid over it, so a required field already set passes. A secret not sent
// is left out: its sealed value is not what the rules check.
func (a *apiCall) checkSettings(spec *settingsSpec, values map[string]any, errs *apiErrors) error {
	stored, err := a.c.store.settingsMap(a)
	if err != nil {
		return err
	}
	merged := spec.form.record(stored)
	for _, name := range spec.form.secrets {
		delete(merged, name)
	}
	maps.Copy(merged, values)

	return a.checkForm([]any{spec.body}, merged, "values", errs)
}

// settingsGroupOrList is the MCP read: the groups, or one when it names one.
func (a *apiCall) settingsGroupOrList() (apiAnswer, error) {
	if a.param("group") == "" {
		return a.settingsGroups()
	}

	return a.settings()
}
