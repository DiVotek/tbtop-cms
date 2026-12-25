package cms

import (
	"maps"
	"slices"

	"github.com/DiVotek/tbtop/packages/go/admin"
)

/* An admin form (a settings page, a collection entry) through the API: its
fields as the API describes them, values sent converted to what the form
stores, and the form's own rules run over the result. */

// formAPIFields are the fields of nodes that keep accepts: a kind the API
// does not check keeps the panel's name (boolean, number, checkboxlist, …),
// a field named in secrets is "secret".
func formAPIFields(ctx *admin.Ctx, nodes []admin.Node, keep func(string) bool, secrets []string) apiTypeFields {
	var out apiTypeFields
	for _, field := range formFields(nodes) {
		name := field.FieldName()
		if keep != nil && !keep(name) {
			continue
		}
		f, ok := toAPIField(field)
		if !ok {
			f = looseAPIField(field)
			f.kind = infoOf(field, false).kind
			f.options = selectOptions(access(field).Option("options"))
		}
		if slices.Contains(secrets, name) {
			f.kind = "secret"
		}
		out = append(out, f.translated(ctx))
	}

	return out
}

// formValues are sent (keys of fs only) as the form stores them: media URLs
// imported, richtext from HTML. Refusals go to errs under prefix.
func (a *apiCall) formValues(fs apiTypeFields, sent map[string]any, prefix string, errs *apiErrors) (map[string]any, error) {
	values := map[string]any{}
	for _, key := range sortedKeys(sent) {
		f, _ := fs.get(key)
		v, err := a.importIn(f, prefix+"."+key, sent[key], errs)
		if err != nil {
			return nil, err
		}
		values[key] = mapLocales(f, v, toStorage)
	}

	return values, nil
}

// checkForm runs the rules of nodes over data, as the panel does on submit
// (the database's unique and exists, the host's rules); failures go to errs
// under prefix.
func (a *apiCall) checkForm(nodes []any, data map[string]any, prefix string, errs *apiErrors) error {
	failed, err := a.c.formErrors(a.adminCtx(), nodes, data)
	if err != nil {
		return err
	}
	for _, key := range sortedKeys(failed) {
		for _, message := range failed[key] {
			errs.add(prefix+"."+key, message)
		}
	}

	return nil
}

// formErrors are what the rules of nodes refuse in data, by field.
func (c *CMS) formErrors(ctx *admin.Ctx, nodes []any, data map[string]any) (admin.ValidationErrors, error) {
	hostRules := admin.DatabaseHostRules()
	if c.panel != nil {
		maps.Copy(hostRules, c.panel.HostRules)
	}
	_, failed, err := admin.Validate(ctx, data, admin.CollectRules(ctx, nodes), admin.ValidateOptions{
		HostRules: hostRules, Attributes: admin.CollectAttributes(ctx, nodes),
	})

	return failed, err
}
