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
)

const fixtures = "../../tests/Golden/fixtures"

// pending are cases a later slice ports, by prefix.
var pending = map[string]string{}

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

func TestGoldenBlog(t *testing.T)    { replay(t, "blog") }
func TestGoldenLanding(t *testing.T) { replay(t, "landing") }

func newClient(t *testing.T) *laraveltest.Client {
	return newClientOn(t, "storage/testing.sqlite")
}

// newClientOn is a client on its own SQLite file, beside another open client.
func newClientOn(t *testing.T, file string) *laraveltest.Client {
	return laraveltest.New(t, bootstrap.Options(),
		laraveltest.Env(map[string]string{
			"APP_ENV":        "testing",
			"DATABASE_URL":   "sqlite:" + file,
			"APP_URL":        "http://localhost",
			"APP_DEBUG":      "false",
			"CACHE_STORE":    "memory",
			"SESSION_DRIVER": "memory",
		}),
		laraveltest.RefreshDatabase,
	)
}

func replay(t *testing.T, scenario string) {
	dir := filepath.Join(fixtures, scenario)
	var input goldenInput
	readJSON(t, filepath.Join(dir, "input.json"), &input)
	now, err := time.Parse(time.RFC3339, input.Now)
	if err != nil {
		t.Fatal(err)
	}

	client := newClient(t)
	client.TravelTo(now)
	seed(t, client, input)

	files, _ := filepath.Glob(filepath.Join(dir, "*.json"))
	sort.Strings(files)
	for _, file := range files {
		name := strings.TrimSuffix(filepath.Base(file), ".json")
		if name == "input" {
			continue
		}
		t.Run(name, func(t *testing.T) {
			for prefix, slice := range pending {
				if strings.HasPrefix(name, prefix) {
					t.Skip("ported in " + slice)
				}
			}
			var c goldenCase
			readJSON(t, file, &c)
			// PHP records each case on its own database: a write runs on a
			// fresh copy so the reads after it see the scenario as given.
			on := client
			if c.Request.Method != "GET" {
				on = newClientOn(t, filepath.Join(t.TempDir(), "case.sqlite"))
				on.TravelTo(now)
				seed(t, on, input)
			}
			check(t, on, c)
		})
	}
}

func readJSON(t *testing.T, path string, into any) {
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
func seed(t *testing.T, client *laraveltest.Client, input goldenInput) {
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
		known := map[string]bool{}
		for _, c := range columns {
			known[c.Name] = true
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
}

func check(t *testing.T, client *laraveltest.Client, c goldenCase) {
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
	defer checkDB(t, client, c.DB)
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
		for _, d := range diff("body", unsigned(got), unsigned(c.Response.Body)) {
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
		for _, d := range diff(key, got[key], want[key]) {
			t.Error(d)
		}
	}
}

// checkDB compares the rows a case pins with the database.
func checkDB(t *testing.T, client *laraveltest.Client, tables map[string][]map[string]any) {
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
				if g := dbValue(got); !reflect.DeepEqual(g, value) {
					t.Errorf("%s #%v.%s = %#v, want %#v", table, want["id"], col, g, value)
				}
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

// diff lists where got and want part, by JSON path; {} and [] differ.
func diff(path string, got, want any) []string {
	switch w := want.(type) {
	case map[string]any:
		g, ok := got.(map[string]any)
		if !ok {
			return []string{fmt.Sprintf("%s: got %s, want %s", path, short(got), short(want))}
		}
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
			case !wok:
				out = append(out, fmt.Sprintf("%s.%s: unexpected %s", path, k, short(gv)))
			default:
				out = append(out, diff(path+"."+k, gv, wv)...)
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
			out = append(out, diff(fmt.Sprintf("%s[%d]", path, i), g[i], w[i])...)
		}

		return out
	}
	if !reflect.DeepEqual(got, want) {
		return []string{fmt.Sprintf("%s: got %s, want %s", path, short(got), short(want))}
	}

	return nil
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
