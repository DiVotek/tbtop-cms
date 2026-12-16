package cms

import (
	"context"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/DiVotek/tbtop/packages/go/admin"
	"go.laravel.com/crypt"
)

// SettingsGroup is a host's own site settings, with an admin page under
// Settings. Each field is stored as "{key}.{field}"; a field's Default is the
// value until an editor saves one, Translatable stores one per locale.
//
//	type Shop struct{}
//
//	func (Shop) Key() string   { return "shop" }
//	func (Shop) Label() string { return "Shop" }
//	func (Shop) Fields(s *admin.S) []admin.Node {
//		return []admin.Node{s.Text("currency").Default("EUR"), s.Text("banner").Translatable()}
//	}
//	func (Shop) Public() bool { return true }
//
// Optional: [Described] for a line under the title, [PublicSettings] to hand
// the values to the site.
type SettingsGroup interface {
	// Key is [a-z][a-z0-9_]*, at most 64 characters, and not site, seo, mail,
	// notifications or analytics.
	Key() string
	Label() string
	// Fields are top-level fields; names may not contain dots. A
	// Secret() password is stored encrypted and left out of the site's
	// values: read it with [Secret].
	Fields(s *admin.S) []admin.Node
}

// SavedSettings is a SettingsGroup told after each save which of its fields
// changed (field name → the saved value; secrets left out), so the host can
// act on a change: rebuild what depends on it, or queue that work. It runs
// after the values are stored; an error shows on the form, the values stay.
type SavedSettings interface {
	Saved(ctx context.Context, changed map[string]any) error
}

// PublicSettings is a SettingsGroup the site reads: its values, resolved
// in the page's locale, are cms.settings.{key}.
type PublicSettings interface {
	Public() bool
}

// reservedSettingsKeys are the prefixes the built-in settings pages store under.
var reservedSettingsKeys = []string{"site", "seo", "mail", "notifications", "analytics"}

var settingsKey = regexp.MustCompile(`^[a-z][a-z0-9_]{0,63}$`)

func (c *CMS) addSettingsGroup(g SettingsGroup) error {
	key := g.Key()
	if !settingsKey.MatchString(key) {
		return fmt.Errorf("Settings group [%s] must match [a-z][a-z0-9_]*, at most 64 characters", key)
	}
	if slices.Contains(reservedSettingsKeys, key) {
		return fmt.Errorf("Settings group [%s] is used by the built-in settings", key)
	}
	if slices.ContainsFunc(c.groups, func(o SettingsGroup) bool { return o.Key() == key }) {
		return fmt.Errorf("Settings group [%s] is already registered", key)
	}
	c.groups = append(c.groups, g)

	return nil
}

func isPublic(g SettingsGroup) bool {
	p, ok := g.(PublicSettings)

	return ok && p.Public()
}

// isSecretField is a Secret() password: stored encrypted, never resolved for
// the site.
func isSecretField(f admin.Field) bool {
	p, ok := f.(*admin.PasswordField)

	return ok && p.IsSecret()
}

// dataFields are fields without the secret ones.
func dataFields(fields []admin.Field) []admin.Field {
	var out []admin.Field
	for _, f := range fields {
		if !isSecretField(f) {
			out = append(out, f)
		}
	}

	return out
}

// groupValues are a group's stored values by field name, the field's default
// when it was never saved.
func groupValues(g SettingsGroup, fields []admin.Field, stored map[string]any) map[string]any {
	values := map[string]any{}
	for _, field := range fields {
		name := field.FieldName()
		if v, ok := stored[g.Key()+"."+name]; ok {
			values[name] = v
		} else {
			values[name] = access(field).DefaultValue()
		}
	}

	return values
}

// publicGroups are the public groups resolved in the request's locale, by key,
// cached per locale under the content version.
func (c *CMS) publicGroups(rc *ResolveContext) (map[string]any, error) {
	return rememberContent(rc, c.store.content, "settings-groups:"+rc.Locale(), func(context.Context) (map[string]any, error) {
		return c.resolvePublicGroups(rc.forPage(nil))
	})
}

func (c *CMS) resolvePublicGroups(rc *ResolveContext) (map[string]any, error) {
	out := map[string]any{}
	var stored map[string]any
	for _, g := range c.groups {
		if !isPublic(g) {
			continue
		}
		if stored == nil {
			var err error
			if stored, err = c.store.settingsMap(rc); err != nil {
				return nil, err
			}
		}
		nodes := g.Fields(admin.NewS(nil))
		fields := dataFields(formFields(nodes))
		values := groupValues(g, fields, stored)
		input := rc.Locales.Flatten(values, translatablePaths(nodes))
		out[g.Key()] = resolveFields(rc, fields, input)
	}

	return out, nil
}

// Settings are every stored setting by key ("site.name", "shop.currency"),
// JSON-decoded.
func (c *CMS) Settings(ctx context.Context) (map[string]any, error) {
	return c.store.settingsMap(ctx)
}

// Secret is a Secret() setting decrypted with the app key: "" when it is unset
// or cleared.
//
//	key, err := cms.Secret(ctx, "shop.api_key")
//
// A value the app key cannot open (APP_KEY changed) is an error.
func Secret(ctx context.Context, key string) (string, error) {
	settings, err := From(ctx).store.settingsMap(ctx)
	if err != nil {
		return "", err
	}
	sealed, _ := settings[key].(string)
	if sealed == "" {
		return "", nil
	}
	plain, err := crypt.DecryptString(ctx, sealed)
	if err != nil {
		return "", fmt.Errorf("tbtop-cms: setting %q: %w", key, err)
	}

	return plain, nil
}

// Setting is the setting key ("shop.currency") for the request: its stored
// value, else its field's default in a registered group; a translatable one
// in the locale being rendered. nil when it is unset or the read fails. It
// reads private groups too, so a block or schema type may use what the site
// props never carry; a Secret() field is nil here, read it with [Secret].
//
//	node.Set("priceCurrency", sc.Context().Setting("shop.currency"))
func (rc *ResolveContext) Setting(key string) any {
	stored, err := rc.site.store.settingsMap(rc)
	if err != nil {
		return nil
	}
	for _, g := range rc.site.groups {
		name, ok := strings.CutPrefix(key, g.Key()+".")
		if !ok {
			continue
		}
		nodes := g.Fields(admin.NewS(nil))
		values := groupValues(g, dataFields(formFields(nodes)), stored)
		if v, ok := values[name]; ok {
			return rc.Locales.Flatten(map[string]any{name: v}, translatablePaths(nodes))[name]
		}
	}
	if isSealed(rc.site, key) {
		return nil
	}
	if m, ok := stored[key].(map[string]any); ok && len(m) > 0 && rc.Locales.isLocaleMap(m, false) {
		return rc.Locales.Pick(m)
	}

	return stored[key]
}

// isSealed is key a Secret() field of a registered group.
func isSealed(c *CMS, key string) bool {
	for _, g := range c.groups {
		name, ok := strings.CutPrefix(key, g.Key()+".")
		if !ok {
			continue
		}
		for _, f := range formFields(g.Fields(admin.NewS(nil))) {
			if f.FieldName() == name && isSecretField(f) {
				return true
			}
		}
	}

	return false
}
