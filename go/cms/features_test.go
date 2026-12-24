package cms

import (
	"encoding/json"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"maps"
	"os"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"testing/fstest"

	laravel "go.laravel.com"
	"go.laravel.com/db"
	"go.laravel.com/db/sqlite"
	"go.laravel.com/laraveltest"

	"github.com/DiVotek/tbtop/packages/go/admin"

	"github.com/DiVotek/tbtop-cms/go/internal/features"
)

/* The feature catalogue of the tbtop-cms-go skill: internal/features says
which handles make a feature, why a site wants it and where its code is. The
handles themselves, and what is on by default, are read here from the code. */

const (
	skillFile     = "../skills/tbtop-cms-go/SKILL.md"
	catalogueFile = "../skills/tbtop-cms-go/features.md"
	indexStart    = "<!-- features:start (written by TestFeatures, see internal/features) -->"
	indexEnd      = "<!-- features:end -->"

	// An agent reads both whole, so neither may grow into a book.
	skillLines, catalogueLines = 100, 150
)

// TestFeatures holds the catalogue to the code: every handle belongs to one
// feature, every feature names handles and a file that exist, and the skill's
// files are what the two give. UPDATE_FEATURES=1 writes the files.
func TestFeatures(t *testing.T) {
	handles := cmsHandles(t)
	owned, problems := assign(handles, features.Areas, features.Plumbing)
	for _, p := range append(problems, fileProblems(os.DirFS("."), features.Areas, owned)...) {
		t.Error(p)
	}
	if t.Failed() {
		return
	}

	skill, err := os.ReadFile(skillFile)
	if err != nil {
		t.Fatal(err)
	}
	before, rest, ok := strings.Cut(string(skill), indexStart)
	_, after, ok2 := strings.Cut(rest, indexEnd)
	if !ok || !ok2 {
		t.Fatalf("%s has no feature index markers", skillFile)
	}
	for _, f := range []struct {
		name, want string
		limit      int
	}{
		{skillFile, before + indexStart + "\n" + featureIndex(features.Areas) + indexEnd + after, skillLines},
		{catalogueFile, catalogue{handles: handles, owned: owned}.text(features.Areas), catalogueLines},
	} {
		if n := strings.Count(f.want, "\n"); n > f.limit {
			t.Errorf("%s has %d lines, over %d: shorten it or join features", f.name, n, f.limit)
		}
		got, _ := os.ReadFile(f.name)
		if string(got) == f.want {
			continue
		}
		if os.Getenv("UPDATE_FEATURES") == "" {
			t.Errorf("%s is stale: run UPDATE_FEATURES=1 go test ./cms -run TestFeatures from go/ and commit it", f.name)
		} else if err := os.WriteFile(f.name, []byte(f.want), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// A handle no feature takes, one two features take, a pattern nothing
// matches, a feature without a why and a file that is gone or has nothing of
// the feature are each named.
func TestAFeatureListOutOfStepWithTheCodeIsRefused(t *testing.T) {
	handles := map[string]handle{"seo.a": {}, "seo.b": {}, "seo.new_thing": {}}
	areas := []features.Area{{Title: "SEO", Features: []features.Feature{
		{Name: "A", Why: "a", Handles: []string{"seo.a", "seo.b"}},
		{Name: "B", Switch: "seo.a", Handles: []string{"seo.b", "seo.gone"}},
	}}}
	owned, problems := assign(handles, areas, nil)
	areas[0].Features[0].File, areas[0].Features[1].File = "gone.go", "moved.go"
	problems = append(problems, fileProblems(fstest.MapFS{"moved.go": {Data: []byte("package cms")}}, areas, owned)...)
	got := strings.Join(problems, "\n")
	for _, want := range []string{
		"seo.new_thing belongs to no feature", "seo.b belongs to both A and B", `B: "seo.gone" matches nothing`,
		"B has no Why", `B: its switch "seo.a" is not one of its handles`,
		`A: its File "gone.go" is not in cms/`, "B: its File moved.go mentions none of its handles",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("no problem says %q in:\n%s", want, got)
		}
	}
}

// handle is one thing a site can use or set; its id is written as
// features.Feature.Handles says.
type handle struct {
	setting bool
	value   any // a setting's default; nil is empty
}

func cmsHandles(t *testing.T) map[string]handle {
	t.Helper()
	out := map[string]handle{}
	sourceHandles(t, out)
	configHandles(reflect.TypeFor[Config](), "Config", out)
	adminHandles(t, out)

	return out
}

// configHandles adds the fields of a config struct. One that holds another
// config stands for its fields (Config.SEO.RobotsDisallow); a pointer to one
// is a switch of its own as well (Config.Backup).
func configHandles(typ reflect.Type, path string, out map[string]handle) {
	for i := range typ.NumField() {
		f := typ.Field(i)
		if !f.IsExported() {
			continue
		}
		id := path + "." + f.Name
		inner, pointer := f.Type, f.Type.Kind() == reflect.Pointer
		if pointer {
			inner = inner.Elem()
		}
		nested := inner.Kind() == reflect.Struct && inner.PkgPath() == typ.PkgPath() &&
			(!pointer || strings.HasSuffix(inner.Name(), "Config"))
		if !nested || pointer {
			out[id] = handle{}
		}
		if nested {
			configHandles(inner, id, out)
		}
	}
}

// sourceHandles adds the exported interfaces and functions, the methods of
// CMS and the commands.
func sourceHandles(t *testing.T, out map[string]handle) {
	t.Helper()
	pkgs, err := parser.ParseDir(token.NewFileSet(), ".", func(info fs.FileInfo) bool {
		return !strings.HasSuffix(info.Name(), "_test.go")
	}, parser.SkipObjectResolution)
	if err != nil {
		t.Fatal(err)
	}
	for _, file := range pkgs["cms"].Files {
		for _, decl := range file.Decls {
			switch d := decl.(type) {
			case *ast.GenDecl:
				typeHandles(d, out)
			case *ast.FuncDecl:
				recv := receiver(d)
				switch {
				case strings.HasSuffix(recv, "Command") && d.Name.Name == "Name":
					name := returnedText(d)
					if name == "" {
						t.Fatalf("%s: its Name is not a plain string", recv)
					}
					out[name] = handle{}
				case !d.Name.IsExported():
				case recv == "":
					out[d.Name.Name+"()"] = handle{}
				case recv == "CMS":
					out["CMS."+d.Name.Name+"()"] = handle{}
				}
			}
		}
	}
}

func typeHandles(d *ast.GenDecl, out map[string]handle) {
	for _, spec := range d.Specs {
		if ts, ok := spec.(*ast.TypeSpec); ok && ts.Name.IsExported() {
			if _, ok := ts.Type.(*ast.InterfaceType); ok {
				out[ts.Name.Name] = handle{}
			}
		}
	}
}

func receiver(d *ast.FuncDecl) string {
	if d.Recv == nil {
		return ""
	}
	typ := d.Recv.List[0].Type
	if star, ok := typ.(*ast.StarExpr); ok {
		typ = star.X
	}
	if name, ok := typ.(*ast.Ident); ok {
		return name.Name
	}

	return "?" // a generic type's method
}

// returnedText is the string literal a function returns, "" for any other body.
func returnedText(d *ast.FuncDecl) string {
	if len(d.Body.List) != 1 {
		return ""
	}
	ret, ok := d.Body.List[0].(*ast.ReturnStmt)
	if !ok || len(ret.Results) != 1 {
		return ""
	}
	lit, ok := ret.Results[0].(*ast.BasicLit)
	if !ok {
		return ""
	}
	text, _ := strconv.Unquote(lit.Value)

	return text
}

// adminHandles adds the settings and the admin pages of a cms with the stock
// page types. No page or setting of the cms's own waits for a Config field;
// only Analytics.Off takes some away.
func adminHandles(t *testing.T, out map[string]handle) {
	t.Helper()
	c := New(Config{PageTypes: DefaultPageTypes(), SchemaTypes: DefaultSchemaTypes(), Backup: &BackupConfig{}, Webhooks: true})
	panel := &admin.Panel{Prefix: "/admin", Packages: []admin.Package{c}}
	client := laraveltest.New(t, laravel.Options{
		Drivers: []db.Driver{sqlite.Driver}, Packages: []laravel.Package{c, admin.New(panel)},
	}, laraveltest.Env(map[string]string{
		"APP_ENV": "testing", "DATABASE_URL": "sqlite::memory:", "SESSION_DRIVER": "memory", "CACHE_STORE": "memory",
	}))
	client.Command("migrate").AssertSuccessful()
	s := admin.NewS(admin.NewCtx(client.Context()))
	ctx := s.Ctx()

	for _, p := range panel.Pages {
		id := p.Name
		if id == "" {
			id = p.Path
		}
		out["page:"+id] = handle{}
	}
	specs, err := c.settingsSpecs(s, ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, spec := range specs {
		settingHandles(t, spec, ctx, out)
	}
}

// typeTemplateKey is a per page type setting: one handle for every type.
var typeTemplateKey = regexp.MustCompile(`^(seo\.type_templates\.)[^.]+`)

func settingHandles(t *testing.T, spec settingsSpec, ctx *admin.Ctx, out map[string]handle) {
	t.Helper()
	wire, err := spec.body.Wire(ctx)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(wire)
	if err != nil {
		t.Fatal(err)
	}
	var body any
	if err := json.Unmarshal(raw, &body); err != nil {
		t.Fatal(err)
	}
	shown := map[string]handle{}
	walkFields(body, shown)
	for _, pair := range spec.form.fields {
		h, ok := shown[pair[0]]
		if !ok {
			t.Fatalf("settings %s: field %s is not on the page", spec.key, pair[0])
		}
		if v, ok := spec.form.defaults[pair[0]]; ok {
			h.value = v
		}
		out[typeTemplateKey.ReplaceAllString(pair[1], "${1}{type}")] = h
	}
}

// walkFields collects the wire's fields by name, with their defaults.
func walkFields(node any, out map[string]handle) {
	switch n := node.(type) {
	case []any:
		for _, child := range n {
			walkFields(child, out)
		}
	case map[string]any:
		options, _ := n["options"].(map[string]any)
		if name, ok := n["name"].(string); ok && options["label"] != nil {
			value := options["default"]
			if value == nil && (n["kind"] == "boolean" || n["kind"] == "checkbox") {
				value = false
			}
			out[name] = handle{setting: true, value: value}

			return // a repeater's inner fields are part of its value
		}
		for _, child := range n {
			walkFields(child, out)
		}
	}
}

// assign gives each feature (by name) its handles, sorted, and names what
// does not add up.
func assign(handles map[string]handle, areas []features.Area, plumbing []string) (map[string][]string, []string) {
	exact, stars := map[string]string{}, map[string]string{} // pattern → feature
	var problems []string
	names := map[string]bool{}
	claim := func(feature string, patterns []string) {
		for _, p := range patterns {
			to := exact
			if strings.HasSuffix(p, "*") {
				to = stars
			}
			if other, taken := to[p]; taken {
				problems = append(problems, fmt.Sprintf("%s belongs to both %s and %s", p, other, feature))
			}
			to[p] = feature
		}
	}
	var claimAll func(list []features.Feature)
	claimAll = func(list []features.Feature) {
		for _, f := range list {
			if names[f.Name] {
				problems = append(problems, "two features are named "+f.Name)
			}
			names[f.Name] = true
			if f.Why == "" {
				problems = append(problems, f.Name+" has no Why")
			}
			claim(f.Name, f.Handles)
			claimAll(f.Parts)
		}
	}
	for _, a := range areas {
		claimAll(a.Features)
	}
	const internal = "Plumbing"
	claim(internal, plumbing)

	owned, used := map[string][]string{}, map[string]bool{}
	for _, id := range slices.Sorted(maps.Keys(handles)) {
		pattern, owner := id, exact[id]
		if owner == "" {
			for p, feature := range stars {
				// The longest pattern wins: seo.og.* over seo.*.
				if strings.HasPrefix(id, strings.TrimSuffix(p, "*")) && (owner == "" || len(p) > len(pattern)) {
					pattern, owner = p, feature
				}
			}
		}
		if owner == "" {
			problems = append(problems, id+" belongs to no feature: add it to one in go/internal/features (a new feature needs a Why)")

			continue
		}
		used[pattern] = true
		owned[owner] = append(owned[owner], id)
	}
	for _, claims := range []map[string]string{exact, stars} {
		for _, p := range slices.Sorted(maps.Keys(claims)) {
			if !used[p] {
				problems = append(problems, fmt.Sprintf("%s: %q matches nothing in the code", claims[p], p))
			}
		}
	}
	var switches func(list []features.Feature)
	switches = func(list []features.Feature) {
		for _, f := range list {
			if f.Switch != "" && !slices.Contains(owned[f.Name], f.Switch) {
				problems = append(problems, fmt.Sprintf("%s: its switch %q is not one of its handles", f.Name, f.Switch))
			}
			switches(f.Parts)
		}
	}
	for _, a := range areas {
		switches(a.Features)
	}

	return owned, problems
}

// fileProblems names the features whose File is not there, or mentions none
// of their handles any more.
func fileProblems(pkg fs.FS, areas []features.Area, owned map[string][]string) []string {
	var problems []string
	var check func(list []features.Feature)
	check = func(list []features.Feature) {
		for _, f := range list {
			raw, err := fs.ReadFile(pkg, f.File)
			ids := owned[f.Name]
			switch {
			case err != nil:
				problems = append(problems, fmt.Sprintf("%s: its File %q is not in cms/", f.Name, f.File))
			case len(ids) > 0 && !slices.ContainsFunc(ids, func(id string) bool { return mentions(string(raw), id) }):
				problems = append(problems, fmt.Sprintf("%s: its File %s mentions none of its handles", f.Name, f.File))
			}
			check(f.Parts)
		}
	}
	for _, a := range areas {
		check(a.Features)
	}

	return problems
}

// mentions reports whether source names a handle: the last part of a Config
// field or method, and a setting in full or, where the group is put before
// it, by its own quoted key.
func mentions(source, id string) bool {
	id = strings.TrimSuffix(strings.TrimPrefix(id, "page:"), ")")
	last := id[strings.LastIndex(id, ".")+1:]
	if strings.HasPrefix(id, "Config.") || strings.HasPrefix(id, "CMS.") {
		return regexp.MustCompile(`\b` + regexp.QuoteMeta(last)).MatchString(source)
	}

	return strings.Contains(source, id) || strings.Contains(source, strconv.Quote(last))
}

// featureIndex is the skill's own list: names only, a line per area.
func featureIndex(areas []features.Area) string {
	var b strings.Builder
	for _, everyday := range []bool{true, false} {
		if everyday {
			b.WriteString("\nEvery day:\n\n")
		} else {
			b.WriteString("\nSet up once, often off until someone turns it on:\n\n")
		}
		for _, a := range areas {
			if a.Everyday != everyday {
				continue
			}
			var names []string
			for _, f := range a.Features {
				names = append(names, f.Name)
			}
			fmt.Fprintf(&b, "- **%s**: %s.\n", a.Title, strings.Join(names, "; "))
		}
	}
	b.WriteString("\n")

	return b.String()
}

// catalogue writes the skill's features.md.
type catalogue struct {
	handles map[string]handle
	owned   map[string][]string // by feature name
}

func (c catalogue) text(areas []features.Area) string {
	var b strings.Builder
	b.WriteString(`<!-- Written by TestFeatures from go/internal/features and the code; do not edit. -->

# What the cms has

A line per feature: what a site gets, whether it is off, and the file to read. The files are in the directory
that ` + "`.agents/skills/tbtop-cms-go/scripts/source-path.sh`" + ` prints (the module cache of the installed version).
The code and its doc comments are the reference: open the file, or
` + "`go doc github.com/DiVotek/tbtop-cms/go/cms <name>`" + `. Settings and their defaults are in ` + "`cms/*settings*.go`" + `.
`)
	for _, a := range areas {
		fmt.Fprintf(&b, "\n## %s\n\n", a.Title)
		for _, f := range a.Features {
			c.write(&b, "", f)
		}
	}

	return b.String()
}

func (c catalogue) write(b *strings.Builder, indent string, f features.Feature) {
	fmt.Fprintf(b, "%s- **%s**%s: %s ", indent, f.Name, c.state(f.Switch), f.Why)
	if name := c.lead(f); name != "" {
		fmt.Fprintf(b, "`%s`, ", name)
	}
	fmt.Fprintf(b, "`cms/%s`.", f.File)
	if f.Note != "" {
		b.WriteString(" " + f.Note)
	}
	b.WriteString("\n")
	for _, part := range f.Parts {
		c.write(b, indent+"  ", part)
	}
}

// lead is the first of the feature's handles to look up: code, a Config field
// or a command.
func (c catalogue) lead(f features.Feature) string {
	for _, id := range f.Handles {
		if h, exact := c.handles[id]; exact && id != f.Switch && !h.setting && !strings.HasPrefix(id, "page:") {
			return id
		}
	}

	return ""
}

// state says whether the feature is on in a site that set nothing, from its
// switch: a setting's default, or the zero value of a Config field, where Off
// and Disable… name what the field takes away.
func (c catalogue) state(id string) string {
	name := id[strings.LastIndex(id, ".")+1:]
	switch h := c.handles[id]; {
	case id == "":
		return ""
	case h.setting && h.value == true, !h.setting && (name == "Off" || strings.HasPrefix(name, "Disable")):
		return " (on; `" + id + "` turns it off)"
	default:
		return " (off until `" + id + "`)"
	}
}
