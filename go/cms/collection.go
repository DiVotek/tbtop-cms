package cms

import (
	"context"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/DiVotek/tbtop/packages/go/admin"
	"go.laravel.com/db"
	"go.laravel.com/schema"

	"github.com/DiVotek/tbtop-cms/go/cms/lang"
	"github.com/DiVotek/tbtop-cms/go/cms/mdtext"
)

/* Collections: kinds of records that are not pages (reviews, team members,
vacancies). The schema is code, like a block's form; the entries are
tbtop_entries rows, edited on the admin's Collections page and read on the site
through a block's collection field or ResolveContext.Collection. Built in:
phones, emails and socials, which feed the site's contacts (JSON-LD identity,
llms.txt, cms.settings). Not ported: entry events and the audit log. */

// Collection is a kind of entry, registered in Config.Collections.
//
//	type Reviews struct{}
//
//	func (Reviews) Key() string   { return "reviews" }
//	func (Reviews) Label() string { return "Reviews" }
//	func (Reviews) Fields(s *admin.S) []admin.Node {
//		return []admin.Node{s.Text("author").Required(), s.Textarea("quote").Translatable(), cms.Field[cms.Pages](s, "services")}
//	}
//
// In a block's form: cms.CollectionPick(s, "reviews", "reviews").Max(6).
//
// Optional: [SingularLabeled], [TitleFielded], [RelatedFielded], and a
// ResolveEntry method found by reflection when the cms starts:
//
//	func (Reviews) ResolveEntry(rc *cms.ResolveContext, in ReviewFields) (Review, error)
//
// in is a struct of the entry's fields (or cms.Input), out one entry as the
// site gets it (the cms adds its id): a struct, or a map with string keys.
// Default: every field by its kind. cms:blocks:types types the entries from
// it, or from the fields.
type Collection interface {
	// Key is stored in each entry's collection column and used in admin
	// URLs: [a-z][a-z0-9_-]*, at most 64 characters.
	Key() string
	// Label is the plural name: the collection's tab in the admin.
	Label() string
	// Fields are the entry form; every field kind a block form takes works.
	// The names id, status and lock_version are the admin's own.
	Fields(s *admin.S) []admin.Node
}

// SingularLabeled names one entry, for the create button (the label by default).
type SingularLabeled interface{ SingularLabel() string }

// TitleFielded names the field shown as the entry's name in the admin list
// and the pickers (the first field by default).
type TitleFielded interface{ TitleField() string }

// RelatedFielded names the pages field the "related to this page" mode
// filters on (the first pages field by default; "" for none).
type RelatedFielded interface{ RelatedField() string }

const resolveEntrySignature = "func(rc *cms.ResolveContext, in YourFields) (YourEntry, error), YourFields a struct or cms.Input, YourEntry a struct or a map with string keys"

// findEntryResolver is the collection's ResolveEntry, checked as a layout's
// ResolveData.
func findEntryResolver(col Collection) (*blockResolver, error) {
	return findFormMethod(col, "ResolveEntry", "collection ["+col.Key()+"]", resolveEntrySignature, col.Fields(admin.NewS(nil)), true)
}

// reservedFields are the field names the entry form keeps for itself.
var reservedFields = []string{"id", "status", "lock_version"}

var collectionKeyPattern = regexp.MustCompile(`^[a-z][a-z0-9_-]{0,63}$`)

func builtInCollections() []Collection { return []Collection{Phones{}, Emails{}, Socials{}} }

func (c *CMS) addCollection(col Collection) error {
	key := col.Key()
	if !collectionKeyPattern.MatchString(key) {
		return fmt.Errorf("Collection key [%s] must match [a-z][a-z0-9_-]* and be at most 64 characters", key)
	}
	if _, taken := c.collections[key]; taken {
		return fmt.Errorf("Collection [%s] is already registered", key)
	}
	// The admin names a collection's table entries_{key} with - as _.
	for _, known := range c.collectionKeys {
		if strings.ReplaceAll(known, "-", "_") == strings.ReplaceAll(key, "-", "_") {
			return fmt.Errorf("Collection [%s] clashes with [%s]: keys may not differ only by - and _", key, known)
		}
	}
	if err := checkEntryFields(col); err != nil {
		return err
	}
	resolver, err := findEntryResolver(col)
	if err != nil {
		return err
	}
	if resolver != nil {
		c.entryResolvers[key] = resolver
	}
	c.collections[key] = col
	c.collectionKeys = append(c.collectionKeys, key)

	return nil
}

// checkEntryFields refuses a reserved field name, a title or related field
// the form does not have (a typo would leave every entry untitled or
// unrelated, silently), and a collection field at any depth: an entry
// picking entries would nest collection reads, and one picking its own
// collection would recurse on every render.
func checkEntryFields(col Collection) error {
	key := col.Key()
	fields := collectionFields(col)
	var names, pagesFields []string
	for _, f := range fields {
		if slices.Contains(reservedFields, f.FieldName()) {
			return fmt.Errorf("Collection [%s] has a field named [%s], which the entry form keeps for itself", key, f.FieldName())
		}
		names = append(names, f.FieldName())
		if infoOf(f, false).resolver == (Pages{}).Kind() {
			pagesFields = append(pagesFields, f.FieldName())
		}
	}
	if title := titleField(col); len(names) > 0 && !slices.Contains(names, title) {
		return fmt.Errorf("Collection [%s]: the title field [%s] is not a field of its form", key, title)
	}
	if related := relatedField(col); related != "" && !slices.Contains(pagesFields, related) {
		return fmt.Errorf("Collection [%s]: the related field [%s] is not a pages field of its form", key, related)
	}
	var nested func(fields []admin.Field) string
	nested = func(fields []admin.Field) string {
		for _, f := range fields {
			info := infoOf(f, false)
			if info.resolver == (CollectionField{}).Kind() {
				return f.FieldName()
			}
			if name := nested(info.children); name != "" {
				return name
			}
		}

		return ""
	}
	if name := nested(fields); name != "" {
		return fmt.Errorf("Collection [%s]: a collection field cannot hold another collection field [%s]", key, name)
	}

	return nil
}

func collectionFields(col Collection) []admin.Field { return formFields(col.Fields(admin.NewS(nil))) }

func singularLabel(col Collection) string {
	if s, ok := col.(SingularLabeled); ok && s.SingularLabel() != "" {
		return s.SingularLabel()
	}

	return col.Label()
}

func titleField(col Collection) string {
	if t, ok := col.(TitleFielded); ok && t.TitleField() != "" {
		return t.TitleField()
	}
	if fields := collectionFields(col); len(fields) > 0 {
		return fields[0].FieldName()
	}

	return "id"
}

func relatedField(col Collection) string {
	if r, ok := col.(RelatedFielded); ok {
		return r.RelatedField()
	}
	for _, f := range collectionFields(col) {
		if infoOf(f, false).resolver == (Pages{}).Kind() {
			return f.FieldName()
		}
	}

	return ""
}

// collectionLabel is the label in the admin's locale: the cms's own strings
// for the built-ins, the collection's otherwise.
func collectionLabel(ctx *admin.Ctx, col Collection, singular bool) string {
	key := "collections." + col.Key() + ".label"
	fallback := col.Label()
	if singular {
		key, fallback = "collections."+col.Key()+".singular", singularLabel(col)
	}
	if ctx != nil && isBuiltInCollection(col.Key()) && lang.Has(ctx, ui(ctx), key) {
		return tr(ctx, key)
	}

	return hostText(ctx, fallback)
}

func isBuiltInCollection(key string) bool {
	return key == PhonesKey || key == EmailsKey || key == SocialsKey
}

// EntryRow is a tbtop_entries row.
type EntryRow struct {
	ID          int64      `db:"id"`
	Collection  string     `db:"collection"`
	RawData     string     `db:"data"`
	Title       string     `db:"title"`
	Status      string     `db:"status"`
	SortOrder   int64      `db:"sort_order"`
	LockVersion int64      `db:"lock_version"`
	CreatedAt   *time.Time `db:"created_at"`
	UpdatedAt   *time.Time `db:"updated_at"`
	// DeletedAt is when the entry went to the trash, nil out of it.
	DeletedAt *time.Time `db:"deleted_at"`
}

// The statuses of a collection entry; only published entries reach the site.
const (
	EntryPublished = "published"
	EntryDraft     = "draft"
)

// TableName is the model's table.
func (EntryRow) TableName() string { return tableEntries }

// Data are the entry's field values.
func (r EntryRow) Data() map[string]any {
	if m := asMap(decodeJSON(&r.RawData)); m != nil {
		return m
	}

	return map[string]any{}
}

// entriesQuery is the collection's entries out of the trash, in the editor's order.
func entriesQuery(key string) *db.Query {
	return db.Table(tableEntries).WhereEq("collection", key).WhereNull("deleted_at").OrderBy("sort_order").OrderBy("id")
}

// entries are a collection's rows in the editor's order; drafts too when withDrafts.
func (store) entries(ctx context.Context, key string, withDrafts bool) ([]EntryRow, error) {
	q := entriesQuery(key)
	if !withDrafts {
		q = q.WhereEq("status", EntryPublished)
	}

	return q.Get[EntryRow](ctx)
}

// entry is the entry of id, nil when there is none or it is in the trash.
func (store) entry(ctx context.Context, id int64) (*EntryRow, error) {
	return firstRow[EntryRow](ctx, db.Table(tableEntries).WhereEq("id", id).WhereNull("deleted_at"))
}

// searchEntries are the first limit entries whose title holds term (any
// case, % and _ literal), drafts included, in the editor's order.
func (store) searchEntries(ctx context.Context, key, term string, limit int) ([]EntryRow, error) {
	q := entriesQuery(key).Limit(limit)
	if term != "" {
		q = admin.WhereContains(q, "title", term)
	}

	return q.Get[EntryRow](ctx)
}

// entriesByID are the collection's entries with these ids, drafts and trashed
// ones too: a stored pick of an entry in the trash still has its name.
func (store) entriesByID(ctx context.Context, key string, ids []int64) ([]EntryRow, error) {
	return db.Table(tableEntries).WhereEq("collection", key).WhereIn("id", ids).Get[EntryRow](ctx)
}

// countEntries counts the collection's entries with these ids, trashed ones
// too: a page that picked one saves, and shows it again once it is restored.
func (st store) countEntries(ctx context.Context, key string, ids []int64) (int, error) {
	return db.Table(tableEntries).WhereEq("collection", key).WhereIn("id", ids).Count(ctx)
}

// insertEntry adds an entry last in the editor's order.
func (s store) insertEntry(ctx context.Context, key, title, status string, data map[string]any) (int64, error) {
	rows, err := db.Table(tableEntries).WhereEq("collection", key).OrderByDesc("sort_order").Limit(1).Get[EntryRow](ctx)
	if err != nil {
		return 0, err
	}
	next := int64(1)
	if len(rows) > 0 {
		next = rows[0].SortOrder + 1
	}
	at := now(ctx)
	id, err := createRow[EntryRow](ctx, db.Values{
		"collection": key, "data": jsonColumn(orEmptyMap(data)), "title": title, "status": status,
		"sort_order": next, "lock_version": 0, "created_at": at, "updated_at": at,
	})
	if err != nil {
		return 0, err
	}

	return id, s.bumped(ctx, auditCreated(ctx, auditEntry, id, "", nil))
}

// updateEntry saves over the row at lockVersion; false when someone else
// saved it in between.
func (s store) updateEntry(ctx context.Context, id, lockVersion int64, title, status string, data map[string]any) (bool, error) {
	written := false
	err := audited(ctx, auditEntry, id, "", nil, func() error {
		var err error
		written, err = updateRow(ctx, id, db.Values{
			"data": jsonColumn(orEmptyMap(data)), "title": title, "status": status,
			"lock_version": lockVersion + 1, "updated_at": now(ctx),
		}, func(e *EntryRow) bool { return e.DeletedAt == nil && e.LockVersion == lockVersion })

		return err
	})

	return written, s.bumped(ctx, err)
}

// trashEntry moves the collection's entry to the trash: the site and the
// lists leave it out, and restoreEntry brings it back in its place. False
// when there is no such entry out of the trash.
func (s store) trashEntry(ctx context.Context, key string, id int64) (bool, error) {
	at := now(ctx)

	return s.moveEntry(ctx, key, id, false, "deleted", func(check func(*EntryRow) bool) (bool, error) {
		return updateRow(ctx, id, db.Values{"deleted_at": at, "updated_at": at}, check)
	})
}

// restoreEntry takes the collection's entry out of the trash as it was, a
// published one back on the site; false when it is not there.
func (s store) restoreEntry(ctx context.Context, key string, id int64) (bool, error) {
	return s.moveEntry(ctx, key, id, true, "restored", func(check func(*EntryRow) bool) (bool, error) {
		return updateRow(ctx, id, db.Values{"deleted_at": nil, "updated_at": now(ctx)}, check)
	})
}

// forceDeleteEntry removes the collection's trashed entry for good; false
// when it is not in the trash.
func (s store) forceDeleteEntry(ctx context.Context, key string, id int64) (bool, error) {
	return s.moveEntry(ctx, key, id, true, "force_deleted", func(check func(*EntryRow) bool) (bool, error) {
		return deleteRow(ctx, id, check)
	})
}

// moveEntry runs write on the collection's entry of id, which must be in the
// trash or out of it as trashed says, and logs event; false when it is not.
func (s store) moveEntry(ctx context.Context, key string, id int64, trashed bool, event string, write func(check func(*EntryRow) bool) (bool, error)) (bool, error) {
	check := func(e *EntryRow) bool { return e.Collection == key && (e.DeletedAt != nil) == trashed }
	// Looked at first: the log takes the event as it is told, done or not.
	row, err := firstRow[EntryRow](ctx, db.Table(tableEntries).WhereEq("id", id))
	if err != nil || row == nil || !check(row) {
		return false, err
	}
	done := false
	err = audited(ctx, auditEntry, id, event, nil, func() error {
		var err error
		done, err = write(check)

		return err
	})

	return done, s.bumped(ctx, err)
}

// addEntryTrash gives the entries the trash pages have.
func addEntryTrash(ctx context.Context) error {
	exists, err := schema.HasColumn(ctx, tableEntries, "deleted_at")
	if err != nil || exists {
		return err
	}

	return schema.Alter(ctx, tableEntries, func(t *schema.Blueprint) { t.SoftDeletes() })
}

// Collection is the published entries of key, each {id, ...fields} in the
// locale, in the editor's order. The list is cached whole per locale under
// the content version (any page, entry, layout, settings or language write
// moves it) until a page goes live or off, and read once per request. An entry that
// fails to resolve is logged and left out; an unknown key is none.
func (rc *ResolveContext) Collection(key string) []map[string]any {
	return rc.collections.get(rc, key, func() []map[string]any {
		col, ok := rc.site.collections[key]
		if !ok {
			report(rc, fmt.Errorf("no collection %q is registered", key), "reading a collection")

			return []map[string]any{}
		}
		out, err := rememberLive(rc, rc.site.store.content, "collection:"+key+":"+rc.Locale(), func(context.Context) ([]map[string]any, error) {
			// No page: the cached list is the same on every page.
			return rc.forPage(nil).loadCollection(col)
		})
		if err != nil {
			report(rc, err, "reading a collection", "cms.collection", key)

			return []map[string]any{}
		}

		return out
	})
}

func (rc *ResolveContext) loadCollection(col Collection) ([]map[string]any, error) {
	key := col.Key()
	rows, err := rc.site.store.entries(rc, key, false)
	if err != nil {
		return nil, err
	}
	nodes := col.Fields(admin.NewS(nil))
	paths := translatablePaths(nodes)
	out := make([]map[string]any, 0, len(rows))
	for _, row := range rows {
		in := Input(rc.Locales.Flatten(row.Data(), paths))
		var fields map[string]any
		if r := rc.site.entryResolvers[key]; r != nil {
			resolved, err := r.call(rc, in)
			if err == nil {
				var value any
				if value, err = toJSONValue(resolved); err == nil {
					fields, _ = value.(map[string]any)
				}
			}
			if err != nil {
				report(rc, err, "resolving a collection entry", "cms.collection", key, "cms.entry.id", row.ID)

				continue
			}
		} else {
			fields = resolveForm(rc, nodes, in)
		}
		entry := map[string]any{}
		for k, v := range fields {
			entry[k] = v
		}
		entry["id"] = row.ID
		if value, err := toJSONValue(entry); err == nil {
			if m, ok := value.(map[string]any); ok {
				entry = m
			}
		}
		out = append(out, entry)
	}

	return out, nil
}

// The built-in collections' keys.
const (
	PhonesKey  = "phones"
	EmailsKey  = "emails"
	SocialsKey = "socials"
)

// Phones are the site's phone numbers, in the editor's order.
type Phones struct{}

// Key implements [Collection].
func (Phones) Key() string { return PhonesKey }

// Label implements [Collection].
func (Phones) Label() string { return "Phones" }

// SingularLabel implements [SingularLabeled].
func (Phones) SingularLabel() string { return "phone" }

// Fields implements [Collection].
func (Phones) Fields(s *admin.S) []admin.Node {
	return []admin.Node{s.Text("number").InputMode("tel").Label("Number").Placeholder("+380 44 000 00 00").Required().Rules("max:40")}
}

// Emails are the site's email addresses.
type Emails struct{}

// Key implements [Collection].
func (Emails) Key() string { return EmailsKey }

// Label implements [Collection].
func (Emails) Label() string { return "Emails" }

// SingularLabel implements [SingularLabeled].
func (Emails) SingularLabel() string { return "email" }

// Fields implements [Collection].
func (Emails) Fields(s *admin.S) []admin.Node {
	return []admin.Node{s.Text("address").InputMode("email").Label("Address").Placeholder("hello@example.com").Required().Rules("email", "max:190")}
}

// Socials are the site's social links (TG → a Telegram channel).
type Socials struct{}

// Key implements [Collection].
func (Socials) Key() string { return SocialsKey }

// Label implements [Collection].
func (Socials) Label() string { return "Social links" }

// SingularLabel implements [SingularLabeled].
func (Socials) SingularLabel() string { return "social link" }

// TitleField implements [TitleFielded].
func (Socials) TitleField() string { return "name" }

// Fields implements [Collection].
func (Socials) Fields(s *admin.S) []admin.Node {
	return []admin.Node{
		s.Text("name").Label("Name").Placeholder("Telegram").Rules("max:40"),
		s.Text("label").Label("Short label").Placeholder("TG").Required().Rules("max:8"),
		s.Text("href").InputMode("url").Label("Link").Required().Rules("url", "max:255"),
	}
}

// siteContacts are the built-in phones, emails and socials collections: the
// identity node reads the first phone and email and the social hrefs.
type siteContacts struct {
	phones, emails []string
	socials        []socialLink
}

type socialLink struct {
	label, name, href string
}

func trimmedText(v any) string {
	s, _ := v.(string)

	return strings.TrimSpace(s)
}

// siteContacts reads the contacts collections in the request's locale.
func (c *CMS) siteContacts(rc *ResolveContext) siteContacts {
	var out siteContacts
	column := func(key, field string) []string {
		var values []string
		for _, e := range rc.Collection(key) {
			if v := trimmedText(e[field]); v != "" {
				values = append(values, v)
			}
		}

		return values
	}
	out.phones = column(PhonesKey, "number")
	out.emails = column(EmailsKey, "address")
	for _, e := range rc.Collection(SocialsKey) {
		label, href := trimmedText(e["label"]), trimmedText(e["href"])
		if label != "" && href != "" {
			out.socials = append(out.socials, socialLink{label: label, name: trimmedText(e["name"]), href: href})
		}
	}

	return out
}

// contacts are the contacts under the settings keys they were stored at
// before the collections took over, in the same row shapes, so a template
// reading cms.settings['site.contacts.phones'] keeps working.
func (c *CMS) contacts(rc *ResolveContext) map[string]any {
	contacts := c.siteContacts(rc)
	phones, emails, socials := []any{}, []any{}, []any{}
	for _, p := range contacts.phones {
		phones = append(phones, map[string]any{"number": p})
	}
	for _, e := range contacts.emails {
		emails = append(emails, map[string]any{"address": e})
	}
	for _, s := range contacts.socials {
		var name any
		if s.name != "" {
			name = s.name
		}
		socials = append(socials, map[string]any{"label": s.label, "name": name, "href": s.href})
	}

	return map[string]any{"site.contacts.phones": phones, "site.contacts.emails": emails, "site.contacts.socials": socials}
}

// contactLines are the site's contacts as "- Label: value" lines for the about
// section and llms.txt: phones, emails, the identity's address and opening
// hours, then one line per social link. Read from the sources the JSON-LD
// identity uses, so both agree.
func (c *CMS) contactLines(rc *ResolveContext) []string {
	settings, err := c.frontendSettings(rc)
	if err != nil {
		report(rc, err, "reading the contacts")

		return nil
	}
	contacts := c.siteContacts(rc)
	node := Obj()
	newSiteIdentity(c, rc, settings).properties(node, rc.Locales, contacts)
	var lines []string
	add := func(label, value string) {
		if value != "" {
			lines = append(lines, "- "+lang.T(rc, rc.Locales.Locale, "llms.contacts."+label)+": "+mdtext.Inline(value))
		}
	}
	add("phone", strings.Join(contacts.phones, ", "))
	add("email", strings.Join(contacts.emails, ", "))
	address, _ := node.Get("address")
	add("address", addressLine(address))
	hours, _ := node.Get("openingHoursSpecification")
	add("hours", hoursLine(rc, hours, rc.Locales.Locale))
	for _, s := range contacts.socials {
		lines = append(lines, "- "+mdtext.Inline(s.label)+": "+mdtext.URL(mdtext.Absolute(s.href, c.baseURL())))
	}

	return lines
}

// addressLine is the PostalAddress parts joined by commas.
func addressLine(address any) string {
	node, ok := address.(*Object)
	if !ok {
		return ""
	}
	var parts []string
	for _, key := range []string{"streetAddress", "addressLocality", "addressRegion", "postalCode", "addressCountry"} {
		if v, _ := node.Get(key); asString(v) != "" {
			parts = append(parts, asString(v))
		}
	}

	return strings.Join(parts, ", ")
}

// hoursLine is "Monday, Tuesday 09:00–18:00; Saturday 10:00–14:00".
func hoursLine(ctx context.Context, specs any, locale string) string {
	list, _ := specs.([]any)
	var rows []string
	for _, raw := range list {
		spec, ok := raw.(*Object)
		if !ok {
			continue
		}
		dayList, _ := spec.Get("dayOfWeek")
		var days []string
		for _, d := range asList(dayList) {
			name := asString(d)
			days = append(days, lang.T(ctx, locale, "settings.seo.days."+strings.ToLower(name[strings.LastIndex(name, "/")+1:])))
		}
		opens, _ := spec.Get("opens")
		closes, _ := spec.Get("closes")
		rows = append(rows, strings.Join(days, ", ")+" "+asString(opens)+"–"+asString(closes))
	}

	return strings.Join(rows, "; ")
}

// checkCollectionFields fails registration on a block's collection field
// that names no registered collection.
func (c *CMS) checkCollectionFields() error {
	var check func(owner string, fields []admin.Field) error
	check = func(owner string, fields []admin.Field) error {
		for _, f := range fields {
			info := infoOf(f, false)
			if info.resolver == (CollectionField{}).Kind() {
				key := collectionKeyOf(f)
				if key == "" {
					return fmt.Errorf("%s: the collection field [%s] names no collection: use cms.CollectionPick", owner, f.FieldName())
				}
				if _, ok := c.collections[key]; !ok {
					return fmt.Errorf("%s: the collection field [%s] lists [%s], which is not a registered collection", owner, f.FieldName(), key)
				}
				if info.translatable {
					return fmt.Errorf("%s: the collection field [%s] is not translatable: the entries carry their own translations", owner, f.FieldName())
				}
			}
			if err := check(owner, info.children); err != nil {
				return err
			}
		}

		return nil
	}
	for _, kind := range c.blockOrder {
		if err := check("Block ["+kind+"]", formFields(c.blocks[kind].fields(admin.NewS(nil)))); err != nil {
			return err
		}
	}

	return nil
}
