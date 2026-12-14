// The golden replay: each scenario under tests/Golden/fixtures is loaded into
// a fresh database and its cases are replayed against the Go port; every
// response must match what the PHP package answered.
package tests

import (
	"encoding/json"
	"fmt"
	"maps"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/laraveltest"
	"go.laravel.com/schema"
	"go.laravel.com/webtest"

	"demo/bootstrap"

	"github.com/DiVotek/tbtop-cms/go/cms"
)

const fixtures = "../../tests/Golden/fixtures"

// pending are cases a later slice ports, by prefix, or where Go parts from
// PHP on purpose.
var pending = map[string]string{
	// Go token = its user's admin rights + read or write (Max 2026-12-07):
	// /token has no scopes and the list is not cut to a category.
	"api-token": "no scopes in Go",
	"api-pages": "no scopes in Go",
}

// goOnlyKeys are response keys the Go API adds and PHP does not have: a
// page's blocks, version and external id (Max 2026-12-07).
var goOnlyKeys = map[string]bool{"blocks": true, "lock_version": true, "external_id": true, "starter_blocks": true, "schema": true}

// comparedHeaders are the response headers a case pins (cache-control is
// Laravel's own default and not the cms's).
var comparedHeaders = []string{"content-type", "location", "link", "x-robots-tag"}

type goldenInput struct {
	Now    string                      `json:"now"`
	Tables map[string][]map[string]any `json:"tables"`
}

type goldenCase struct {
	Request struct {
		Method  string            `json:"method"`
		URI     string            `json:"uri"`
		Headers map[string]string `json:"headers"`
		Body    map[string]any    `json:"body"`
	} `json:"request"`
	Response struct {
		Status  int               `json:"status"`
		Headers map[string]string `json:"headers"`
		Body    any               `json:"body"`
	} `json:"response"`
	// DB are the rows the request leaves, by table: only the columns listed
	// are compared.
	DB map[string][]map[string]any `json:"db"`
}

func TestGoldenBlog(t *testing.T)    { replay(t, "blog", nil) }
func TestGoldenLanding(t *testing.T) { replay(t, "landing", nil) }

// The system-pages host declares tests/Golden/Host SearchPage and CartPage.
func TestGoldenSystemPages(t *testing.T) {
	replay(t, "system-pages", func(c *cms.Config) {
		c.SystemPages = append(c.SystemPages,
			cms.SystemPage{Key: "search", Name: "Search", Slug: "find", Layout: "promo",
				Content: []map[string]any{{"kind": "faq", "data": map[string]any{"heading": map[string]any{"en": "Search tips"}}}}},
			cms.SystemPage{Key: "cart", Name: "Shopping cart", Type: "landing", NoIndex: true},
		)
	})
}

func newClient(t *testing.T) *laraveltest.Client {
	return newClientOn(t, "storage/testing.sqlite", nil)
}

// newClientOn is a client on its own SQLite file, beside another open client;
// withCMS changes the host's cms config (nil keeps the demo's).
func newClientOn(t *testing.T, file string, withCMS func(*cms.Config)) *laraveltest.Client {
	return newTestClient(t, bootstrap.OptionsWith(withCMS, nil),
		testEnv(t, "DATABASE_URL", "sqlite:"+file),
		laraveltest.RefreshDatabase,
	)
}

func replay(t *testing.T, scenario string, withCMS func(*cms.Config)) {
	dir := filepath.Join(fixtures, scenario)
	var input goldenInput
	readJSON(t, filepath.Join(dir, "input.json"), &input)
	now, err := time.Parse(time.RFC3339, input.Now)
	if err != nil {
		t.Fatal(err)
	}

	client := newClientOn(t, "storage/testing.sqlite", withCMS)
	client.TravelTo(now)
	seed(t, client, input)
	ids := newAliases(input)

	files, _ := filepath.Glob(filepath.Join(dir, "*.json"))
	sort.Strings(files)
	// A command case is setup the reads see: it runs first, on the
	// scenario's database.
	var cases []string
	for _, file := range files {
		name := strings.TrimSuffix(filepath.Base(file), ".json")
		if name == "input" {
			continue
		}
		var c goldenCase
		readJSON(t, file, &c)
		if c.Request.Method != "COMMAND" {
			cases = append(cases, file)

			continue
		}
		t.Run(name, func(t *testing.T) {
			res := client.Command(c.Request.URI)
			if res.Code != c.Response.Status {
				t.Errorf("exit %d, want %d\n%s%s", res.Code, c.Response.Status, res.Stdout, res.Stderr)
			}
			checkDB(t, client, c.DB, ids)
		})
	}
	for _, file := range cases {
		name := strings.TrimSuffix(filepath.Base(file), ".json")
		t.Run(name, func(t *testing.T) {
			for prefix, slice := range pending {
				if strings.HasPrefix(name, prefix) {
					t.Skip("skipped: " + slice)
				}
			}
			var c goldenCase
			readJSON(t, file, &c)
			// PHP records each case on its own database: a write runs on a
			// fresh copy so the reads after it see the scenario as given.
			on := client
			if c.Request.Method != "GET" {
				on = newClientOn(t, filepath.Join(t.TempDir(), "case.sqlite"), withCMS)
				on.TravelTo(now)
				seed(t, on, input)
			}
			// robots.txt is closed outside production; PHP has no such rule,
			// so its golden is replayed on a production client.
			if name == "robots" {
				on = newTestClient(t, bootstrap.OptionsWith(withCMS, nil),
					testEnv(t, "DATABASE_URL", "sqlite:"+filepath.Join(t.TempDir(), "case.sqlite"), "APP_ENV", "production"),
					laraveltest.RefreshDatabase,
				)
				on.TravelTo(now)
				seed(t, on, input)
				c.Request.URI = "http://localhost" + c.Request.URI // APP_URL's host, trusted in production
			}
			check(t, on, c, ids)
		})
	}
}

func readJSON(t testing.TB, path string, into any) {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(raw, into); err != nil {
		t.Fatalf("%s: %v", path, err)
	}
}

// seed inserts the scenario's rows as SQLite stored them; columns a Go table
// lacks are left out. users go first: the profiles reference them.
func seed(t testing.TB, client *laraveltest.Client, input goldenInput) {
	ctx := client.Context()
	tables := slices.Sorted(maps.Keys(input.Tables))
	if i := slices.Index(tables, "users"); i > 0 {
		tables = append([]string{"users"}, slices.Delete(tables, i, i+1)...)
	}
	for _, table := range tables {
		rows := input.Tables[table]
		ok, err := schema.HasTable(ctx, table)
		if err != nil {
			t.Fatal(err)
		}
		if !ok {
			continue
		}
		columns, err := schema.Columns(ctx, table)
		if err != nil {
			t.Fatal(err)
		}
		known, boolean := map[string]bool{}, map[string]bool{}
		for _, c := range columns {
			known[c.Name] = true
			boolean[c.Name] = c.Type == "boolean"
		}
		for _, row := range rows {
			values := db.Values{}
			for k, v := range row {
				if !known[k] {
					continue
				}
				// JSON numbers decode as float64; a whole one goes in as an
				// integer, or a string column would read "1.0".
				if f, ok := v.(float64); ok && f == float64(int64(f)) {
					v = int64(f)
				}
				// SQLite stores a boolean as 0/1; Postgres takes only a bool.
				if n, ok := v.(int64); ok && boolean[k] {
					v = n != 0
				}
				values[k] = v
			}
			// The PHP fixture's token user model stands for the host's own.
			if table == "personal_access_tokens" {
				values["tokenable_type"] = `App\Models\User`
			}
			if err := db.Table(table).Insert(ctx, values); err != nil {
				t.Fatalf("seed %s: %v", table, err)
			}
		}
	}
	syncSequences(t, client)
}

func check(t *testing.T, client *laraveltest.Client, c goldenCase, ids *aliases) {
	t.Helper()
	req := client.WithoutRedirects()
	for k, v := range c.Request.Headers {
		req = req.WithHeader(k, v)
	}
	var res *webtest.Response
	switch c.Request.Method {
	case "GET":
		res = req.Get(c.Request.URI)
	case "POST":
		if strings.HasPrefix(c.Request.URI, "/api/") {
			res = req.PostJSON(c.Request.URI, c.Request.Body)

			break
		}
		form := url.Values{}
		for k, v := range c.Request.Body {
			form.Set(k, fmt.Sprint(v))
		}
		res = req.Post(c.Request.URI, form)
	default:
		t.Skipf("method %s is not replayed yet", c.Request.Method)
	}
	defer checkDB(t, client, c.DB, ids)
	if res.Status != c.Response.Status {
		t.Errorf("status %d, want %d\n%s", res.Status, c.Response.Status, truncate(res.Body))
	}
	for _, name := range comparedHeaders {
		want, pinned := c.Response.Headers[name]
		got := res.Header.Get(name)
		if !pinned && got == "" {
			continue
		}
		if got != want {
			t.Errorf("header %s = %q, want %q", name, got, want)
		}
	}
	if want, ok := c.Response.Body.(string); ok {
		if res.Body != want {
			t.Errorf("body differs:\n--- got\n%s\n--- want\n%s", res.Body, want)
		}

		return
	}
	if strings.HasPrefix(c.Request.URI, "/api/") {
		var got any
		if err := json.Unmarshal([]byte(res.Body), &got); err != nil {
			t.Fatalf("body is not JSON: %v\n%s", err, truncate(res.Body))
		}
		for _, d := range diff("body", unsigned(got), unsigned(c.Response.Body), ids) {
			t.Error(d)
		}

		return
	}
	var got map[string]any
	if err := json.Unmarshal([]byte(res.Body), &got); err != nil {
		t.Fatalf("body is not JSON: %v\n%s", err, truncate(res.Body))
	}
	want, _ := c.Response.Body.(map[string]any)
	// head is laravel-go's own prop (the server-rendered <head> tags); PHP has none.
	if props, ok := got["props"].(map[string]any); ok {
		delete(props, "head")
	}
	for _, key := range []string{"component", "url", "props"} {
		for _, d := range diff(key, got[key], want[key], ids) {
			t.Error(d)
		}
	}
}

// checkDB compares the rows a case pins with the database.
func checkDB(t *testing.T, client *laraveltest.Client, tables map[string][]map[string]any, ids *aliases) {
	t.Helper()
	ctx := client.Context()
	for table, rows := range tables {
		count, err := db.Table(table).Count(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if int(count) != len(rows) {
			t.Errorf("%s: %d rows, want %d", table, count, len(rows))
		}
		for _, want := range rows {
			for col, value := range want {
				got, err := db.Table(table).WhereEq("id", want["id"]).Value[any](ctx, col)
				if err != nil {
					t.Errorf("%s #%v.%s: %v", table, want["id"], col, err)

					continue
				}
				g := dbValue(got)
				if reflect.DeepEqual(g, value) {
					continue
				}
				// A JSON column compares by value (key order, aliases).
				if gs, ok := g.(string); ok {
					if ws, ok := value.(string); ok {
						var gj, wj any
						if json.Unmarshal([]byte(gs), &gj) == nil && json.Unmarshal([]byte(ws), &wj) == nil && gj != nil {
							for _, d := range diff(fmt.Sprintf("%s #%v.%s", table, want["id"], col), gj, wj, ids) {
								t.Error(d)
							}

							continue
						}
					}
				}
				t.Errorf("%s #%v.%s = %#v, want %#v", table, want["id"], col, g, value)
			}
		}
	}
}

// dbValue is a column value as the fixture's JSON has it.
func dbValue(v any) any {
	switch x := v.(type) {
	case []byte:
		return string(x)
	case time.Time:
		return x.UTC().Format(time.DateTime)
	case int64:
		return float64(x)
	case string:
		// The Go tables keep created_by/updated_by as strings (a host's ids
		// may be uuids); PHP's are integers.
		if n, err := strconv.ParseInt(x, 10, 64); err == nil && strconv.FormatInt(n, 10) == x {
			return float64(n)
		}
	case bool:
		if x {
			return float64(1)
		}

		return float64(0)
	}

	return v
}

// diff lists where got and want part, by JSON path; {} and [] differ; ids
// PHP generated compare as aliases.
// emptyObjectPaths end the paths where Go sends {} for PHP's empty array,
// on purpose: the generated CmsProp types them as objects keyed by name.
var emptyObjectPaths = []string{".cms.systemPages"}

func diff(path string, got, want any, ids *aliases) []string {
	if w, ok := want.([]any); ok && len(w) == 0 && slices.ContainsFunc(emptyObjectPaths, func(p string) bool { return strings.HasSuffix(path, p) }) {
		if g, ok := got.(map[string]any); ok && len(g) == 0 {
			return nil
		}
	}
	switch w := want.(type) {
	case map[string]any:
		g, ok := got.(map[string]any)
		if !ok {
			return []string{fmt.Sprintf("%s: got %s, want %s", path, short(got), short(want))}
		}
		g = ids.renameKeys(g, w)
		var out []string
		keys := map[string]bool{}
		for k := range w {
			keys[k] = true
		}
		for k := range g {
			keys[k] = true
		}
		names := make([]string, 0, len(keys))
		for k := range keys {
			names = append(names, k)
		}
		slices.Sort(names)
		for _, k := range names {
			gv, gok := g[k]
			wv, wok := w[k]
			switch {
			case !gok:
				out = append(out, fmt.Sprintf("%s.%s: missing, want %s", path, k, short(wv)))
			case !wok && goOnlyKeys[k] && strings.HasPrefix(path, "body"):
				// A key the Go API adds on purpose; PHP never sent it.
			case !wok:
				out = append(out, fmt.Sprintf("%s.%s: unexpected %s", path, k, short(gv)))
			default:
				out = append(out, diff(path+"."+k, gv, wv, ids)...)
			}
		}

		return out
	case []any:
		g, ok := got.([]any)
		if !ok || len(g) != len(w) {
			return []string{fmt.Sprintf("%s: got %s, want %s", path, short(got), short(want))}
		}
		var out []string
		for i := range w {
			out = append(out, diff(fmt.Sprintf("%s[%d]", path, i), g[i], w[i], ids)...)
		}

		return out
	}
	if w, ok := want.(string); ok {
		if g, ok := got.(string); ok && ids.match(w, g) {
			return nil
		}
	}
	if !reflect.DeepEqual(got, want) {
		return []string{fmt.Sprintf("%s: got %s, want %s", path, short(got), short(want))}
	}

	return nil
}

// aliases pair the ULIDs PHP generated during a scenario (block ids of the
// pages a command created) with the ones the port generated in the same
// place: the first sighting names the pair, every later one must agree. Ids
// from input.json compare exactly.
type aliases struct {
	given map[string]bool
	to    map[string]string
}

var generatedULID = regexp.MustCompile(`^01[0-9A-HJKMNP-TV-Za-hjkmnp-tv-z]{24}$`)

func newAliases(input goldenInput) *aliases {
	a := &aliases{given: map[string]bool{}, to: map[string]string{}}
	var walk func(v any)
	walk = func(v any) {
		switch x := v.(type) {
		case string:
			if generatedULID.MatchString(x) {
				a.given[x] = true
			} else if strings.HasPrefix(x, "[") || strings.HasPrefix(x, "{") {
				var inner any
				if json.Unmarshal([]byte(x), &inner) == nil {
					walk(inner)
				}
			}
		case []any:
			for _, e := range x {
				walk(e)
			}
		case map[string]any:
			for _, e := range x {
				walk(e)
			}
		}
	}
	for _, rows := range input.Tables {
		for _, row := range rows {
			walk(row)
		}
	}

	return a
}

// renameKeys is got with each key that stands for a generated key of want
// (an element keyed by block id) renamed to it.
func (a *aliases) renameKeys(got, want map[string]any) map[string]any {
	if a == nil {
		return got
	}
	out := got
	for k := range want {
		port, ok := a.to[k]
		if _, own := got[k]; own || !ok {
			continue
		}
		if v, has := got[port]; has {
			out = maps.Clone(out)
			delete(out, port)
			out[k] = v
		}
	}

	return out
}

// match reports whether got stands where PHP had want.
func (a *aliases) match(want, got string) bool {
	if a == nil || a.given[want] || !generatedULID.MatchString(want) {
		return want == got
	}
	if port, ok := a.to[want]; ok {
		return port == got
	}
	a.to[want] = got

	return true
}

func short(v any) string {
	raw, _ := json.Marshal(v)

	return truncate(string(raw))
}

func truncate(s string) string {
	if len(s) > 600 {
		return s[:600] + "…"
	}

	return s
}

// unsigned drops what a signed preview link owes to its app key and host
// from an API body: PHP signs with a random test key on localhost. The path
// and expiry stay compared.
func unsigned(body any) any {
	strip := func(page any) {
		previews, _ := page.(map[string]any)["preview_url"].(map[string]any)
		for locale, link := range previews {
			if s, ok := link.(string); ok {
				u, err := url.Parse(s)
				if err != nil {
					continue
				}
				previews[locale] = u.EscapedPath() + "?expires=" + u.Query().Get("expires")
			}
		}
	}
	m, ok := body.(map[string]any)
	if !ok {
		return body
	}
	if pages, ok := m["data"].([]any); ok {
		for _, p := range pages {
			strip(p)
		}
	} else {
		strip(m)
	}

	return body
}
