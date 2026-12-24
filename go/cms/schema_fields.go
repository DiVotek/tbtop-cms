package cms

import (
	"fmt"
	"slices"
	"strings"

	"github.com/DiVotek/tbtop/packages/go/admin"
)

/* A schema type's own facts, filled in per page: a SoftwareApplication's
version and repository, an Event's dates. The values sit in the page's seo
column under the type's SeoKey, edited in the SEO tab while the type is the
page's schema, written through the API and MCP as schema.fields, and listed by
cms.site.describe. */

// SchemaTypeFields is a schema type with fields an editor fills in per page.
// Optional on a [SchemaType]. The values sit in the page's seo under SeoKey
// (seo.software below), by field name, a translatable field by locale; Build
// reads them from sc.Page.Seo():
//
//	type Software struct{}
//
//	func (Software) Key() string    { return "SoftwareApplication" }
//	func (Software) SeoKey() string { return "software" }
//	func (Software) Fields(s *admin.S) []admin.Node {
//		return []admin.Node{
//			s.Text("softwareVersion").Label("Version"),
//			s.Text("codeRepository").Label("Repository").Rules("nullable", "url:http,https"),
//		}
//	}
//	func (Software) Build(sc cms.SchemaContext) []any {
//		node := sc.BaseNode("SoftwareApplication")
//		values, _ := sc.Page.Seo()["software"].(map[string]any)
//		node.Set("softwareVersion", values["softwareVersion"])
//		return []any{node}
//	}
//
// A SeoKey the cms keeps its own seo values under (title, description,
// focus_keyword, og_title, og_description, canonical, og_image, schema)
// fails the start. Two schema types may share a SeoKey, and then their values.
type SchemaTypeFields interface {
	SchemaType
	SeoKey() string
	Fields(s *admin.S) []admin.Node
}

// cmsSeoKeys are the seo keys the cms keeps its own values under.
var cmsSeoKeys = []string{"title", "description", "focus_keyword", "og_title", "og_description", "canonical", "og_image", "schema"}

// checkSchemaFields refuses a SchemaTypeFields whose SeoKey is not a key or
// is one of the cms's own.
func checkSchemaFields(t SchemaType) error {
	f, ok := t.(SchemaTypeFields)
	if !ok {
		return nil
	}
	if err := checkKey("Schema type SeoKey", f.SeoKey()); err != nil {
		return err
	}
	if slices.Contains(cmsSeoKeys, f.SeoKey()) {
		return fmt.Errorf("Schema type [%s] keeps its fields under seo.%s, where the cms keeps its own: pick another SeoKey", t.Key(), f.SeoKey())
	}

	return nil
}

// schemaKeysOf are the registered schema types a page may pick, its type's
// first (the one it publishes when it picked none).
func (c *CMS) schemaKeysOf(page *PageRow) []string {
	t, ok := c.mostSpecific(page)
	if !ok {
		return nil
	}

	return slices.DeleteFunc(slices.Clone(t.schemaTypes()), func(k string) bool {
		_, known := c.schemaTypes[k]

		return !known
	})
}

// schemaFieldsOf is schema type key's SchemaTypeFields, if it has fields.
func (c *CMS) schemaFieldsOf(key string) (SchemaTypeFields, bool) {
	f, ok := c.schemaTypes[key].(SchemaTypeFields)

	return f, ok
}

// apiSchemaFields are schema type key's fields as the API checks and shows
// them; nil for a type without fields.
func (c *CMS) apiSchemaFields(s *admin.S, key string) apiTypeFields {
	f, ok := c.schemaFieldsOf(key)
	if !ok {
		return nil
	}
	var out apiTypeFields
	for _, field := range formFields(f.Fields(s)) {
		af := looseAPIField(field)
		if s.Ctx() != nil {
			af = af.translated(s.Ctx())
		}
		out = append(out, af)
	}

	return out
}

// schemaInputName is a schema field's input name in the page editor.
func schemaInputName(seoKey, name string) string { return "schema_" + seoKey + "__" + name }

// schemaFieldNodes are the SEO tab's sections of the page's schema types with
// fields, each shown while its type is picked (always when it is the only one).
func (c *CMS) schemaFieldNodes(s *admin.S, ctx *admin.Ctx, page *PageRow) ([]admin.Node, error) {
	keys := c.schemaKeysOf(page)
	var out []admin.Node
	var ec *EditorContext
	for _, key := range keys {
		f, ok := c.schemaFieldsOf(key)
		if !ok {
			continue
		}
		if ec == nil {
			var err error
			if ec, err = c.editorContext(ctx); err != nil {
				return nil, err
			}
		}
		seoKey := f.SeoKey()
		nodes := c.renamedForm(f.Fields(s), func(name string) string { return schemaInputName(seoKey, name) }, ec)
		section := s.Section(nodes...).Title(c.schemaLabel(func(k string) (string, bool) {
			label := tr(ctx, k)

			return label, label != k
		}, key))
		switch {
		case len(keys) < 2:
		case key == keys[0]:
			// The type's first is what the page publishes while it picked none.
			section = section.HiddenIf(admin.CondAll(admin.CondNeq("schema_type", key), admin.CondNot(admin.CondEmpty("schema_type"))))
		default:
			section = section.HiddenIf(admin.CondNeq("schema_type", key))
		}
		out = append(out, section)
	}

	return out, nil
}

// schemaFieldRecord are the stored schema values under their input names.
func (c *CMS) schemaFieldRecord(page *PageRow, record map[string]any) {
	keys := c.schemaKeysOf(page)
	seo := page.Seo()
	for _, key := range keys {
		f, ok := c.schemaFieldsOf(key)
		if !ok {
			continue
		}
		stored := asMap(seo[f.SeoKey()])
		for _, field := range formFields(f.Fields(admin.NewS(nil))) {
			value := stored[field.FieldName()]
			if value == nil && infoOf(field, false).multiple {
				value = []any{}
			}
			record[schemaInputName(f.SeoKey(), field.FieldName())] = value
		}
	}
}

// foldSchemaFields lays the submitted values of the picked schema type's
// fields over seo[SeoKey].
func (c *CMS) foldSchemaFields(form map[string]any, page *PageRow, seo map[string]any) {
	key := asString(asMap(seo["schema"])["type"])
	keys := c.schemaKeysOf(page)
	if !slices.Contains(keys, key) {
		if len(keys) == 0 {
			return
		}
		key = keys[0]
	}
	f, ok := c.schemaFieldsOf(key)
	if !ok {
		return
	}
	values := cloneMap(asMap(seo[f.SeoKey()]))
	if values == nil {
		values = map[string]any{}
	}
	touched := false
	for _, name := range fieldNamesOf(f.Fields(admin.NewS(nil))) {
		// An untouched empty field stays out of seo, so a save that changes
		// nothing there leaves the column as it was.
		if v, sent := form[schemaInputName(f.SeoKey(), name)]; sent && jsonColumn(v) != jsonColumn(values[name]) {
			values[name] = v
			touched = true
		}
	}
	if touched {
		seo[f.SeoKey()] = values
	}
}

// apiSchema is a page's schema as the API gives it: the type it publishes
// and, for a type with fields, their stored values.
func (c *CMS) apiSchema(p *PageRow) *Object {
	keys := c.schemaKeysOf(p)
	if len(keys) == 0 {
		return Obj("type", c.pageSchema(p).Key())
	}
	key := c.pageSchema(p).Key()
	out := Obj("type", key)
	if f, ok := c.schemaFieldsOf(key); ok {
		out.Set("fields", c.apiSchemaFields(admin.NewS(nil), key).present(orEmptyMap(asMap(p.Seo()[f.SeoKey()]))))
	}

	return out
}

// schemaInput checks a write's schema ({type, fields}) for page p (nil and
// typ for a new page): type one of the page type's schema types, fields
// those of the type it ends up with. It lays the result over seo.
func (c *CMS) schemaInput(s *admin.S, keys []string, current string, seo map[string]any, sent any, r pageRules, errs *apiErrors) {
	obj, isObj := sent.(map[string]any)
	if !isObj {
		if sent != nil {
			errs.add("schema", "The schema field must be an object with type and fields.")
		}

		return
	}
	fitsArrayOf(errs, "schema", obj, []string{"type", "fields"})
	key := current
	if v, has := obj["type"]; has && v != nil {
		text, isString := v.(string)
		switch {
		case !isString:
			errs.add("schema.type", msgNotString("schema.type"))

			return
		case !slices.Contains(keys, text):
			errs.add("schema.type", fmt.Sprintf("This page may publish only %s; found: %s.", joinOr(keys), text))

			return
		}
		key = text
		seo["schema"] = map[string]any{"type": key}
	}
	values, has := obj["fields"]
	if !has || values == nil {
		return
	}
	f, ok := c.schemaFieldsOf(key)
	fields := c.apiSchemaFields(s, key)
	if !ok {
		errs.add("schema.fields", fmt.Sprintf("Schema type [%s] has no fields of its own.", key))

		return
	}
	if !fitsArrayOf(errs, "schema.fields", values, fields.keys()) {
		return
	}
	sentValues := asMap(values)
	for _, field := range fields {
		if v, sentKey := sentValues[field.key]; sentKey {
			r.fieldValue(field, "schema.fields."+field.key, v, errs)
		}
	}
	seo[f.SeoKey()] = fields.overlay(cloneMap(asMap(seo[f.SeoKey()])), sentValues)
}

// joinOr is keys as "A, B or C".
func joinOr(keys []string) string {
	switch len(keys) {
	case 0:
		return "none"
	case 1:
		return keys[0]
	}

	return strings.Join(keys[:len(keys)-1], ", ") + " or " + keys[len(keys)-1]
}
