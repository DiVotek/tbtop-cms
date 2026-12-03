package cms

import (
	"context"
	"errors"
	"regexp"
	"strings"
	"time"

	"go.laravel.com/db"

	"github.com/DiVotek/tbtop-cms/go/cms/lang"
)

/* The languages a site is written and served in, edited from Settings →
Languages: the locale catalog (PHP LocaleCatalog), the save with the guards
PHP's LanguageObserver runs on every write, soft delete, restore and force
delete. Every write bumps the content version (PHP's LanguagesChanged
invalidates the content cache) and goes to the audit log. */

// localeCatalog is the ISO 639-1 code => native name a new language is
// picked from: widely used left-to-right languages only (the admin has no
// RTL support). In PHP's order.
var localeCatalog = []struct{ code, name, og string }{
	{"en", "English", "en_US"}, {"uk", "Українська", "uk_UA"}, {"de", "Deutsch", "de_DE"},
	{"fr", "Français", "fr_FR"}, {"es", "Español", "es_ES"}, {"it", "Italiano", "it_IT"},
	{"pl", "Polski", "pl_PL"}, {"cs", "Čeština", "cs_CZ"}, {"sk", "Slovenčina", "sk_SK"},
	{"ro", "Română", "ro_RO"}, {"bg", "Български", "bg_BG"}, {"el", "Ελληνικά", "el_GR"},
	{"tr", "Türkçe", "tr_TR"}, {"pt", "Português", "pt_PT"}, {"nl", "Nederlands", "nl_NL"},
	{"sv", "Svenska", "sv_SE"}, {"no", "Norsk", "nb_NO"}, {"da", "Dansk", "da_DK"},
	{"fi", "Suomi", "fi_FI"}, {"et", "Eesti", "et_EE"}, {"lv", "Latviešu", "lv_LV"},
	{"lt", "Lietuvių", "lt_LT"}, {"hu", "Magyar", "hu_HU"}, {"hr", "Hrvatski", "hr_HR"},
	{"sr", "Српски", "sr_RS"}, {"sl", "Slovenščina", "sl_SI"}, {"ja", "日本語", "ja_JP"},
	{"zh", "中文", "zh_CN"}, {"ko", "한국어", "ko_KR"}, {"hi", "हिन्दी", "hi_IN"},
	{"th", "ไทย", "th_TH"}, {"vi", "Tiếng Việt", "vi_VN"}, {"id", "Bahasa Indonesia", "id_ID"},
}

// catalogName is the locale's native name, "" when the catalog lacks it.
func catalogName(code string) string {
	for _, l := range localeCatalog {
		if l.code == code {
			return l.name
		}
	}

	return ""
}

// defaultOgLocale is the og:locale a new language gets, nil when unknown.
func defaultOgLocale(code string) *string {
	for _, l := range localeCatalog {
		if l.code == code {
			og := l.og

			return &og
		}
	}

	return nil
}

var ogLocalePattern = regexp.MustCompile(`^[a-z]{2,3}_[A-Z]{2}$`)

// LanguageError is a refused language write: Key under languages.{Key},
// with :locale filled.
type LanguageError struct {
	Key    string
	Locale string
}

func (e *LanguageError) Error() string { return e.Message(lang.Fallback) }

// Message is the reason in locale.
func (e *LanguageError) Message(locale string) string {
	return lang.With(lang.Bundled(locale), "languages."+e.Key, "locale", e.Locale)
}

func refuseLanguage(key, locale string) error { return &LanguageError{Key: key, Locale: locale} }

// LanguageInput is a language form: Locale and Name only on create (the
// name comes from the catalog), Name and OgLocale only on edit.
type LanguageInput struct {
	Locale, Name, OgLocale                     string
	IsDefault, IsAdminActive, IsFrontendActive bool
	SortOrder                                  int64
}

// languageRecord is a tbtop_languages row, trashed ones too.
type languageRecord struct {
	LanguageRow
	DeletedAt *time.Time `db:"deleted_at"`
}

func languageByID(ctx context.Context, id int64, trashed bool) (*languageRecord, error) {
	q := db.Table(tableLanguages).WhereEq("id", id)
	if !trashed {
		q = q.WhereNull("deleted_at")
	}
	rows, err := q.Limit(1).Get[languageRecord](ctx)
	if err != nil || len(rows) == 0 {
		return nil, err
	}

	return &rows[0], nil
}

// SaveLanguage creates (id 0) or edits a language in one transaction: a
// deleted locale picked again is restored, not inserted twice. A refused
// value is a *LanguageError; ErrNotFound when id is gone.
func (c *CMS) SaveLanguage(ctx context.Context, in LanguageInput, id int64) (int64, error) {
	err := db.Transaction(ctx, func(ctx context.Context) error {
		var err error
		id, err = c.persistLanguage(ctx, in, id)

		return err
	})

	return id, c.store.bumped(ctx, err)
}

func (c *CMS) persistLanguage(ctx context.Context, in LanguageInput, id int64) (int64, error) {
	if id == 0 {
		return c.createLanguage(ctx, in)
	}
	current, err := languageByID(ctx, id, false)
	if err != nil {
		return 0, err
	}
	if current == nil {
		return 0, ErrNotFound
	}
	next := current.LanguageRow
	next.Name = in.Name
	if next.OgLocale, err = guardOgLocale(in.OgLocale); err != nil {
		return 0, err
	}

	return id, c.writeLanguage(ctx, current.LanguageRow, next, in)
}

func (c *CMS) createLanguage(ctx context.Context, in LanguageInput) (int64, error) {
	name := catalogName(in.Locale)
	if name == "" {
		return 0, &LanguageError{Key: "validation.locale_unknown"}
	}
	rows, err := db.Table(tableLanguages).WhereEq("locale", in.Locale).Limit(1).Get[languageRecord](ctx)
	if err != nil {
		return 0, err
	}
	if len(rows) > 0 && rows[0].DeletedAt == nil {
		return 0, &LanguageError{Key: "validation.locale_taken"}
	}
	if len(rows) > 0 {
		// Re-picking a deleted locale revives its row: the trashed row still
		// holds the unique locale.
		trashed := rows[0].LanguageRow
		if err := c.restoreLanguageRow(ctx, trashed); err != nil {
			return 0, err
		}
		next := trashed
		next.Locale, next.Name = in.Locale, name

		return trashed.ID, c.writeLanguage(ctx, trashed, next, in)
	}
	row := LanguageRow{Locale: in.Locale, Name: name, OgLocale: defaultOgLocale(in.Locale)}
	applyLanguageFlags(&row, in)
	if err := guardNewLanguage(&row); err != nil {
		return 0, err
	}
	at := now(ctx)
	newID, err := db.Table(tableLanguages).InsertGetID(ctx, db.Values{
		"name": row.Name, "locale": row.Locale, "og_locale": row.OgLocale, "is_default": row.IsDefault,
		"is_admin_active": row.IsAdminActive, "is_frontend_active": row.IsFrontendActive,
		"sort_order": row.SortOrder, "created_at": at, "updated_at": at,
	})
	if err != nil {
		return 0, err
	}
	if err := soleDefault(ctx, row, newID); err != nil {
		return 0, err
	}

	return newID, auditCreated(ctx, auditLanguage, newID, "created", nil)
}

func applyLanguageFlags(row *LanguageRow, in LanguageInput) {
	row.IsDefault, row.IsAdminActive, row.IsFrontendActive, row.SortOrder = in.IsDefault, in.IsAdminActive, in.IsFrontendActive, in.SortOrder
}

// writeLanguage saves next over the stored before, through the observer's
// guards; turning a language into the default logs default_changed.
func (c *CMS) writeLanguage(ctx context.Context, before, next LanguageRow, in LanguageInput) error {
	applyLanguageFlags(&next, in)
	if err := guardLanguageUpdate(ctx, before, &next); err != nil {
		return err
	}
	event, auditCtx := "", map[string]any(nil)
	if !before.IsDefault && next.IsDefault {
		previous, err := defaultLanguage(ctx)
		if err != nil {
			return err
		}
		event, auditCtx = "default_changed", map[string]any{"previous_language_id": nil, "previous_locale": nil}
		if previous != nil {
			auditCtx = map[string]any{"previous_language_id": previous.ID, "previous_locale": previous.Locale}
		}
	}

	return audited(ctx, auditLanguage, before.ID, event, auditCtx, func() error {
		_, err := db.Table(tableLanguages).WhereEq("id", before.ID).Update(ctx, db.Values{
			"name": next.Name, "locale": next.Locale, "og_locale": next.OgLocale, "is_default": next.IsDefault,
			"is_admin_active": next.IsAdminActive, "is_frontend_active": next.IsFrontendActive,
			"sort_order": next.SortOrder, "updated_at": now(ctx),
		})
		if err != nil {
			return err
		}

		return soleDefault(ctx, next, before.ID)
	})
}

func defaultLanguage(ctx context.Context) (*LanguageRow, error) {
	rows, err := db.Table(tableLanguages).WhereNull("deleted_at").WhereEq("is_default", true).Limit(1).Get[LanguageRow](ctx)
	if err != nil || len(rows) == 0 {
		return nil, err
	}

	return &rows[0], nil
}

// soleDefault unsets every other default once row is the default (PHP's
// LanguageObserver::saved, not logged there either).
func soleDefault(ctx context.Context, row LanguageRow, id int64) error {
	if !row.IsDefault {
		return nil
	}
	_, err := db.Table(tableLanguages).WhereEq("is_default", true).WhereNe("id", id).Update(ctx, db.Values{"is_default": false})

	return err
}

// guardOgLocale: blank clears it, anything else must be language_TERRITORY.
func guardOgLocale(value string) (*string, error) {
	og := strings.TrimSpace(value)
	if og == "" {
		return nil, nil
	}
	if !ogLocalePattern.MatchString(og) {
		return nil, &LanguageError{Key: "validation.og_locale_format"}
	}

	return &og, nil
}

// normalize is the observer's saving(): the default is active everywhere,
// and a language off in the admin is off on the site.
func normalizeLanguage(row *LanguageRow) {
	if row.IsDefault {
		row.IsAdminActive, row.IsFrontendActive = true, true

		return
	}
	if !row.IsAdminActive {
		row.IsFrontendActive = false
	}
}

func guardNewLanguage(row *LanguageRow) error {
	if !row.IsDefault && row.IsFrontendActive && !row.IsAdminActive {
		return refuseLanguage("errors.frontend_requires_admin", row.Locale)
	}
	normalizeLanguage(row)

	return nil
}

// guardLanguageUpdate: the only default cannot be unset, and the site
// cannot be switched on while the admin stays off (switching the admin off
// takes the site with it).
func guardLanguageUpdate(ctx context.Context, before LanguageRow, next *LanguageRow) error {
	if before.IsDefault && !next.IsDefault {
		n, err := db.Table(tableLanguages).WhereEq("is_default", true).WhereNe("id", before.ID).Count(ctx)
		if err != nil {
			return err
		}
		if n == 0 {
			return refuseLanguage("errors.only_default", next.Locale)
		}
	}
	if !next.IsDefault {
		adminFlippedOff := before.IsAdminActive && !next.IsAdminActive
		frontendTurnedOn := !before.IsFrontendActive && next.IsFrontendActive
		if frontendTurnedOn && !next.IsAdminActive && !adminFlippedOff {
			return refuseLanguage("errors.frontend_requires_admin", next.Locale)
		}
	}
	normalizeLanguage(next)

	return nil
}

// DeleteLanguage moves a language to the trash; the default is refused.
func (c *CMS) DeleteLanguage(ctx context.Context, id int64) error {
	row, err := languageByID(ctx, id, false)
	if err != nil || row == nil {
		return err
	}
	if row.IsDefault {
		return refuseLanguage("errors.default_not_deletable", row.Locale)
	}

	return c.store.bumped(ctx, audited(ctx, auditLanguage, id, "deleted", nil, func() error {
		at := now(ctx)
		_, err := db.Table(tableLanguages).WhereEq("id", id).Update(ctx, db.Values{"deleted_at": at, "updated_at": at})

		return err
	}))
}

// RestoreLanguage brings a trashed language back.
func (c *CMS) RestoreLanguage(ctx context.Context, id int64) error {
	row, err := languageByID(ctx, id, true)
	if err != nil {
		return err
	}
	if row == nil || row.DeletedAt == nil {
		return ErrNotFound
	}

	return c.store.bumped(ctx, c.restoreLanguageRow(ctx, row.LanguageRow))
}

func (c *CMS) restoreLanguageRow(ctx context.Context, row LanguageRow) error {
	return audited(ctx, auditLanguage, row.ID, "restored", nil, func() error {
		_, err := db.Table(tableLanguages).WhereEq("id", row.ID).Update(ctx, db.Values{"deleted_at": nil, "updated_at": now(ctx)})

		return err
	})
}

// ForceDeleteLanguage removes a trashed language for good.
func (c *CMS) ForceDeleteLanguage(ctx context.Context, id int64) error {
	row, err := languageByID(ctx, id, true)
	if err != nil {
		return err
	}
	if row == nil || row.DeletedAt == nil {
		return ErrNotFound
	}
	if row.IsDefault {
		return refuseLanguage("errors.default_not_deletable", row.Locale)
	}

	return c.store.bumped(ctx, audited(ctx, auditLanguage, id, "force_deleted", nil, func() error {
		_, err := db.Table(tableLanguages).WhereEq("id", id).Delete(ctx)

		return err
	}))
}

// isLanguageRefusal reports whether err is a refused value, not a failure.
func isLanguageRefusal(err error) (*LanguageError, bool) {
	var refused *LanguageError

	return refused, errors.As(err, &refused)
}
