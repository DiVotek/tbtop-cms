package cms

import (
	"errors"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"go.laravel.com/db"

	"github.com/DiVotek/tbtop/packages/go/admin"
)

// importMedia is POST /media: one library item imported from a public url
// through the admin's own import (allowed hosts, public addresses only, size
// and type, variants). A refusal is a 422 with the library's message.
func (a *apiCall) importMedia() (apiAnswer, error) {
	var errs apiErrors
	link := a.mediaString(&errs, "url", 2048, true)
	if link != "" && !isWebURL(link) {
		errs.add("url", "The url field must be a valid URL.")
	}
	name := a.mediaString(&errs, "name", 255, false)
	alt := a.mediaString(&errs, "alt", 255, false)
	if !errs.empty() {
		return apiInvalid(&errs), nil
	}
	if p := a.c.panel; p == nil || p.Media == nil {
		return apiMessage(404, "Not Found."), nil
	}
	item, refusal, err := a.importFile(link, name, alt)
	if err != nil {
		return apiAnswer{}, err
	}
	if refusal != "" {
		return apiMessage(422, refusal), nil
	}

	return apiJSON(201, Obj("id", item.ID, "url", a.c.absoluteMediaURL(item.URL))), nil
}

// importFile imports the file at link into the library; refusal is the
// library's message when it refuses the file.
func (a *apiCall) importFile(link, name, alt string) (admin.MediaItem, string, error) {
	p := a.c.panel
	if p == nil || p.Media == nil {
		return admin.MediaItem{}, "The site has no media library.", nil
	}
	item, err := p.ImportMedia(a, admin.MediaImport{URL: link, Name: name, Alt: alt})
	var refusal *admin.MediaRefusal
	if errors.As(err, &refusal) {
		return item, (&admin.Ctx{Locale: "en"}).Trans("media.errors." + refusal.Reason), nil
	}

	return item, "", err
}

// mediaString is a string field of POST media: required or nullable, at
// most max characters.
func (a *apiCall) mediaString(errs *apiErrors, key string, max int, required bool) string {
	value, present := a.input[key]
	if required && isMissing(value, present) {
		errs.add(key, msgRequired(key))

		return ""
	}
	if value == nil {
		return ""
	}
	s, ok := value.(string)
	switch {
	case !ok:
		errs.add(key, msgNotString(key))
	case utf8.RuneCountInString(s) > max:
		errs.add(key, msgMax(key, max))
	default:
		return s
	}

	return ""
}

// apiMedia is a library item as GET media lists it.
type apiMedia struct {
	MediaRow
	Name      string     `db:"name"`
	Size      int64      `db:"size"`
	CreatedAt *time.Time `db:"created_at"`
}

func (a *apiCall) mediaJSON(m *apiMedia) *Object {
	url, _ := a.c.mediaURL(&m.MediaRow)
	if url != "" {
		url = a.c.absoluteMediaURL(url)
	}

	return Obj(
		"id", m.ID, "name", m.Name, "url", url, "alt", m.Alt, "mime", m.Mime,
		"width", m.Width, "height", m.Height, "size", m.Size, "created_at", isoTime(m.CreatedAt),
	)
}

func mediaListQuery() *db.Query {
	return db.Table(tableMedia).Select("id", "disk", "path", "mime", "alt", "width", "height", "sizes", "name", "size", "created_at")
}

// mediaIndex is GET media: the library, the last added first, 50 a page; q
// matches the name or the alt text, any case. An agent finds a file the
// editor uploaded here instead of importing it again.
func (a *apiCall) mediaIndex() (apiAnswer, error) {
	var errs apiErrors
	per := perPage(a.input, &errs)
	term, _ := stringFilter(a.input, "q", &errs)
	if !errs.empty() {
		return apiInvalid(&errs), nil
	}
	if ok, err := hasTable(a, tableMedia); err != nil || !ok {
		return apiMessage(404, "Not Found."), err
	}
	q := mediaListQuery()
	if term = strings.TrimSpace(term); term != "" {
		pattern := "%" + term + "%"
		q = q.WhereGroup(func(g *db.Query) *db.Query {
			return g.OrWhereLike("name", pattern, false).OrWhereLike("alt", pattern, false)
		})
	}
	total, err := q.Count(a)
	if err != nil {
		return apiAnswer{}, err
	}
	page := pageNumber(a.input)
	rows, err := q.OrderByDesc("id").Offset(int((page - 1) * per)).Limit(int(per)).Get[apiMedia](a)
	if err != nil {
		return apiAnswer{}, err
	}
	data := []any{}
	for i := range rows {
		data = append(data, a.mediaJSON(&rows[i]))
	}

	return apiJSON(200, Obj("data", data, "meta", pageMeta(page, per, int64(total)))), nil
}

// mediaShow is GET media/{media}: one library item.
func (a *apiCall) mediaShow() (apiAnswer, error) {
	id, err := strconv.ParseInt(a.param("media"), 10, 64)
	if err != nil {
		return apiMessage(404, "Not Found."), nil
	}
	if ok, err := hasTable(a, tableMedia); err != nil || !ok {
		return apiMessage(404, "Not Found."), err
	}
	row, err := firstRow[apiMedia](a, mediaListQuery().WhereEq("id", id))
	if err != nil || row == nil {
		return apiMessage(404, "Not Found."), err
	}

	return apiJSON(200, a.mediaJSON(row)), nil
}
