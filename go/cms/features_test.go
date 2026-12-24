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
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	laravel "go.laravel.com"
	"go.laravel.com/db"
	"go.laravel.com/db/sqlite"
	"go.laravel.com/laraveltest"

	"github.com/DiVotek/tbtop/packages/go/admin"

	"github.com/DiVotek/tbtop-cms/go/internal/features"
)

/* The feature catalogue of the tbtop-cms-go skill: internal/features says
which handles make a feature and why a site wants it, the rest (defaults,
places in the admin, descriptions) is read here from the code. */

const (
	skillFile    = "../skills/tbtop-cms-go/SKILL.md"
	catalogueDir = "../skills/tbtop-cms-go/features"
	indexStart   = "<!-- features:start (written by TestFeatures, see internal/features) -->"
	indexEnd     = "<!-- features:end -->"

	// An agent reads SKILL.md whole and an area's file when it needs one, so
	// neither may grow into a book.
	skillLines, areaLines = 100, 150
)

// TestFeatures holds the catalogue to the code: every handle belongs to one
// feature, every feature names handles that exist, and the skill's files are
// what the two give. UPDATE_FEATURES=1 writes the files.
func TestFeatures(t *testing.T) {
	handles := cmsHandles(t)
	owned, problems := assign(handles, features.Areas, features.Plumbing)
	notes, noteProblems := readNotes(features.Notes, features.Areas)
	for _, p := range append(problems, noteProblems...) {
		t.Error(p)
	}
	if t.Failed() {
		return
	}

	for id, h := range handles {
		if brief(h.doc) == "" && !slices.Contains(owned["Plumbing"], id) {
			t.Errorf("%s has no description: write its doc comment", id)
		}
	}
	c := catalogue{handles: handles, owned: owned, notes: notes}
	files := map[string]string{}
	for _, area := range features.Areas {
		files[filepath.Join(catalogueDir, area.Key+".md")] = c.areaFile(area)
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
	files[skillFile] = before + indexStart + "\n" + featureIndex(features.Areas) + indexEnd + after

	old, _ := filepath.Glob(filepath.Join(catalogueDir, "*.md"))
	for _, name := range old {
		if _, kept := files[name]; !kept {
			files[name] = ""
		}
	}
	for _, name := range slices.Sorted(maps.Keys(files)) {
		limit := areaLines
		if name == skillFile {
			limit = skillLines
		}
		if n := strings.Count(files[name], "\n"); n > limit {
			t.Errorf("%s has %d lines, over %d: shorten the notes, join features, or split it (an area in two, a part of the skill into a file of its own)", name, n, limit)
		}
		got, _ := os.ReadFile(name)
		if string(got) == files[name] {
			continue
		}
		switch {
		case os.Getenv("UPDATE_FEATURES") == "":
			t.Errorf("%s is stale: run UPDATE_FEATURES=1 go test ./cms -run TestFeatures from go/ and commit it", name)
		case files[name] == "":
			err = os.Remove(name)
		default:
			_ = os.MkdirAll(filepath.Dir(name), 0o755)
			err = os.WriteFile(name, []byte(files[name]), 0o644)
		}
		if err != nil {
			t.Fatal(err)
		}
	}
}

// A handle no feature takes, one two features take, a pattern nothing
// matches and a feature without a why are each named.
func TestAFeatureListOutOfStepWithTheCodeIsRefused(t *testing.T) {
	handles := map[string]handle{"seo.a": {}, "seo.b": {}, "seo.new_thing": {}}
	areas := []features.Area{{Key: "seo", Title: "SEO", Features: []features.Feature{
		{Name: "A", Why: "a", Handles: []string{"seo.a", "seo.b"}},
		{Name: "B", Switch: "seo.a", Handles: []string{"seo.b", "seo.gone"}},
	}}}
	_, problems := assign(handles, areas, nil)
	got := strings.Join(problems, "\n")
	for _, want := range []string{
		"seo.new_thing belongs to no feature", "seo.b belongs to both A and B", `B: "seo.gone" matches nothing`,
		"B has no Why", `B: its switch "seo.a" is not one of its handles`,
	} {
		if !strings.Contains(got, want) {
			t.Errorf("no problem says %q in:\n%s", want, got)
		}
	}
}

// handle is one thing a site can use or set; its id is written as
// features.Feature.Handles says.
type handle struct {
	doc     string
	where   string // a setting's or a page's place in the admin
	setting bool
	code    bool // an interface, a function or a method of CMS
	value   any  // a setting's default; nil is empty
}

func cmsHandles(t *testing.T) map[string]handle {
	t.Helper()
	out := map[string]handle{}
	fields := sourceHandles(t, out)
	configHandles(reflect.TypeFor[Config](), "Config", fields, out)
	adminHandles(t, out)

	return out
}

// configHandles adds the fields of a config struct. One that holds another
// config stands for its fields (Config.SEO.RobotsDisallow); a pointer to one
// is a switch of its own as well (Config.Backup).
func configHandles(typ reflect.Type, path string, docs map[string]string, out map[string]handle) {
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
			out[id] = handle{doc: docs[typ.Name()+"."+f.Name]}
		}
		if nested {
			configHandles(inner, id, docs, out)
		}
	}
}

// sourceHandles adds the exported interfaces and functions, the methods of
// CMS and the commands, and returns the structs' field docs ("Config.SEO").
func sourceHandles(t *testing.T, out map[string]handle) map[string]string {
	t.Helper()
	pkgs, err := parser.ParseDir(token.NewFileSet(), ".", func(info fs.FileInfo) bool {
		return !strings.HasSuffix(info.Name(), "_test.go")
	}, parser.ParseComments)
	if err != nil {
		t.Fatal(err)
	}
	fields := map[string]string{}
	names, descriptions := map[string]string{}, map[string]string{}
	for _, file := range pkgs["cms"].Files {
		for _, decl := range file.Decls {
			switch d := decl.(type) {
			case *ast.GenDecl:
				typeHandles(d, fields, out)
			case *ast.FuncDecl:
				recv := receiver(d)
				switch {
				case strings.HasSuffix(recv, "Command") && d.Name.Name == "Name":
					names[recv] = returnedText(d)
				case strings.HasSuffix(recv, "Command") && d.Name.Name == "Description":
					descriptions[recv] = returnedText(d)
				case !d.Name.IsExported():
				case recv == "":
					out[d.Name.Name+"()"] = handle{code: true, doc: d.Doc.Text()}
				case recv == "CMS":
					out["CMS."+d.Name.Name+"()"] = handle{code: true, doc: d.Doc.Text()}
				}
			}
		}
	}
	for recv, name := range names {
		if name == "" || descriptions[recv] == "" {
			t.Fatalf("%s: its Name or Description is not a plain string", recv)
		}
		out[name] = handle{doc: descriptions[recv]}
	}

	return fields
}

func typeHandles(d *ast.GenDecl, fields map[string]string, out map[string]handle) {
	for _, spec := range d.Specs {
		ts, ok := spec.(*ast.TypeSpec)
		if !ok {
			continue
		}
		switch typ := ts.Type.(type) {
		case *ast.InterfaceType:
			if doc := ts.Doc.Text() + d.Doc.Text(); ts.Name.IsExported() {
				out[ts.Name.Name] = handle{code: true, doc: doc}
			}
		case *ast.StructType:
			for _, f := range typ.Fields.List {
				for _, name := range f.Names {
					fields[ts.Name.Name+"."+name.Name] = f.Doc.Text()
				}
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

	places := map[string]string{}
	for _, p := range panel.Pages {
		id, place := p.Name, ""
		if id == "" {
			id = p.Path
		}
		if p.Nav != nil {
			place = p.Nav.LabelFn(ctx)
			if p.Nav.Group != "" {
				place = p.Nav.Group + " → " + place
			}
		}
		places[p.Name] = place
		title := p.Title
		if title == "" && p.Nav != nil {
			title = p.Nav.LabelFn(ctx)
		}
		out["page:"+id] = handle{doc: title, where: place}
	}
	specs, err := c.settingsSpecs(s, ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, spec := range specs {
		page := "cms." + spec.key + "-settings"
		if spec.key == "notifications" {
			page = "cms.notification-settings"
		}
		place, known := places[page]
		if !known {
			t.Fatalf("no admin page for the settings %q", spec.key)
		}
		if place == "" { // a tab of the site's settings page
			place = places["cms.site-settings"] + " → " + spec.label
		}
		settingHandles(t, spec, ctx, place, out)
	}
}

// typeTemplateKey is a per page type setting: one handle for every type.
var typeTemplateKey = regexp.MustCompile(`^(seo\.type_templates\.)[^.]+`)

func settingHandles(t *testing.T, spec settingsSpec, ctx *admin.Ctx, place string, out map[string]handle) {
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
	walkFields(body, place, shown)
	for _, pair := range spec.form.fields {
		h, ok := shown[pair[0]]
		if !ok {
			t.Fatalf("settings %s: field %s is not on the page", spec.key, pair[0])
		}
		if v, ok := spec.form.defaults[pair[0]]; ok {
			h.value = v
		}
		key := typeTemplateKey.ReplaceAllString(pair[1], "${1}{type}")
		if key != pair[1] {
			h.doc, _, _ = strings.Cut(h.doc, ":")
		}
		out[key] = h
	}
}

// walkFields collects the wire's fields by name: label and helper text as
// the doc, the tabs above as the place.
func walkFields(node any, place string, out map[string]handle) {
	switch n := node.(type) {
	case []any:
		for _, child := range n {
			walkFields(child, place, out)
		}
	case map[string]any:
		if n["kind"] == "tabs" {
			options, _ := n["options"].(map[string]any)
			tabs, _ := options["tabs"].([]any)
			for _, tab := range tabs {
				tab := tab.(map[string]any)
				walkFields(tab["body"], place+" → "+tab["label"].(string), out)
			}

			return
		}
		options, _ := n["options"].(map[string]any)
		if name, ok := n["name"].(string); ok && options["label"] != nil {
			doc := fmt.Sprint(options["label"])
			if help, ok := options["helperText"].(string); ok {
				doc += ". " + help
			}
			value := options["default"]
			if value == nil && (n["kind"] == "boolean" || n["kind"] == "checkbox") {
				value = false
			}
			out[name] = handle{setting: true, doc: doc, where: place, value: value}

			return // a repeater's inner fields are part of its value
		}
		for _, child := range n {
			walkFields(child, place, out)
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

// introOf is where readNotes keeps an area's introduction, apart from the
// features' names.
func introOf(area features.Area) string { return "area:" + area.Key }

// readNotes are the hand-written texts by feature name, and the areas'
// introductions by introOf.
func readNotes(from fs.FS, areas []features.Area) (map[string]string, []string) {
	notes, taken := map[string]string{}, map[string]bool{}
	var problems []string
	for _, area := range areas {
		name := "notes/" + area.Key + ".md"
		taken[name] = true
		raw, err := fs.ReadFile(from, name)
		if err != nil {
			continue // an area without notes
		}
		names := map[string]bool{}
		for _, f := range area.Features {
			names[f.Name] = true
			for _, part := range f.Parts {
				names[part.Name] = true
			}
		}
		for i, section := range strings.Split("\n"+string(raw), "\n## ") {
			title, text, _ := strings.Cut(section, "\n")
			switch {
			case i == 0:
				notes[introOf(area)] = strings.TrimSpace(section)
			case !names[title]:
				problems = append(problems, fmt.Sprintf("%s: no feature of the area is named %q", name, title))
			default:
				notes[title] = strings.TrimSpace(text)
			}
		}
	}
	files, _ := fs.Glob(from, "notes/*")
	for _, f := range files {
		if !taken[f] {
			problems = append(problems, f+" is named after no area")
		}
	}

	return notes, problems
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
			fmt.Fprintf(&b, "- **%s** (`features/%s.md`): %s.\n", a.Title, a.Key, strings.Join(names, "; "))
		}
	}
	b.WriteString("\n")

	return b.String()
}

var (
	docLink     = regexp.MustCompile(`\[([A-Z][\w.]*)\]`)
	sentenceEnd = regexp.MustCompile(`[.:](?:\s|$)`)
)

// brief is a doc comment's first sentence, on one line.
func brief(doc string) string {
	doc, _, _ = strings.Cut(strings.TrimSpace(doc), "\n\n")
	doc = docLink.ReplaceAllString(strings.Join(strings.Fields(doc), " "), "$1")
	for _, end := range sentenceEnd.FindAllStringIndex(doc, -1) {
		if first := doc[:end[0]]; strings.Count(first, "(") <= strings.Count(first, ")") {
			doc = first

			break
		}
	}

	return strings.TrimRight(strings.TrimSpace(doc), ".:")
}

// catalogue writes the area files.
type catalogue struct {
	handles map[string]handle
	owned   map[string][]string // by feature name
	notes   map[string]string   // as readNotes gives them
}

func (c catalogue) areaFile(area features.Area) string {
	var b strings.Builder
	fmt.Fprintf(&b, "<!-- Written by TestFeatures from go/internal/features and the code; do not edit. -->\n\n# %s\n\n", area.Title)
	if intro := c.notes[introOf(area)]; intro != "" {
		b.WriteString(intro + "\n\n")
	}
	b.WriteString("`go doc github.com/DiVotek/tbtop-cms/go/cms <name>` has the details of any name below: read it before using one.\n")
	for _, f := range area.Features {
		c.write(&b, "##", f)
	}

	return b.String()
}

func (c catalogue) write(b *strings.Builder, level string, f features.Feature) {
	fmt.Fprintf(b, "\n%s %s\n\n%s\n", level, f.Name, f.Why)
	if state := c.state(f.Switch); state != "" {
		fmt.Fprintf(b, "\n%s\n", state)
	}
	if note := c.notes[f.Name]; note != "" {
		fmt.Fprintf(b, "\n%s\n", note)
	}
	var lines, code []string
	for _, id := range c.owned[f.Name] {
		h := c.handles[id]
		switch {
		case h.code:
			code = append(code, "`"+id+"`")
		case h.setting && slices.Contains(lines, "- "+c.settingsLine(f, id)):
		case h.setting:
			lines = append(lines, "- "+c.settingsLine(f, id))
		case strings.HasPrefix(id, "page:"):
			line := fmt.Sprintf("- `%s` admin page: %s", strings.TrimPrefix(id, "page:"), h.doc)
			if h.where != "" {
				line += " (" + h.where + ")"
			}
			lines = append(lines, line)
		default:
			lines = append(lines, fmt.Sprintf("- `%s`: %s", id, brief(h.doc)))
		}
	}
	if len(code) > 0 {
		// Names only: what each does is its doc comment.
		lines = append(lines, "- `go doc`: "+strings.Join(code, ", "))
	}
	if len(lines) > 0 {
		b.WriteString("\n" + strings.Join(lines, "\n") + "\n")
	}
	for _, part := range f.Parts {
		c.write(b, level+"#", part)
	}
}

// settingsLine is a setting's line, or the one line of the settings of a
// deeper group (seo.identity.address.*), which gives their labels only.
func (c catalogue) settingsLine(f features.Feature, id string) string {
	h := c.handles[id]
	if group := id[:strings.LastIndex(id, ".")]; strings.Count(group, ".") >= 2 {
		var names, labels []string
		for _, other := range c.owned[f.Name] {
			if name, ok := strings.CutPrefix(other, group+"."); ok && c.handles[other].setting && !strings.Contains(name, ".") {
				names = append(names, name)
				labels = append(labels, brief(c.handles[other].doc))
			}
		}
		if len(names) > 1 {
			return fmt.Sprintf("`%s.{%s}` (%s): %s", group, strings.Join(names, ","), h.where, strings.Join(labels, "; "))
		}
	}
	line := fmt.Sprintf("`%s` (%s", id, h.where)
	if h.value != nil {
		line += fmt.Sprintf("; default `%v`", h.value)
	}

	return line + "): " + strings.TrimRight(h.doc, ".")
}

// state says whether the feature is on in a site that set nothing, from its
// switch: a setting's default, or the zero value of a Config field, where Off
// and Disable… name what the field takes away.
func (c catalogue) state(id string) string {
	h := c.handles[id]
	name := id[strings.LastIndex(id, ".")+1:]
	switch {
	case id == "":
		return ""
	case h.setting && (h.value == true):
		return "**On by default**; `" + id + "` turns it off."
	case h.setting && h.value == false:
		return "**Off by default**; `" + id + "` turns it on."
	case h.setting && h.value == nil:
		return "**Off** until `" + id + "` is filled in."
	case h.setting:
		return fmt.Sprintf("**Off** until `%s` is changed from `%v`.", id, h.value)
	case name == "Off" || strings.HasPrefix(name, "Disable"):
		return "**On by default**; the host's `" + id + "` turns it off."
	default:
		return "**Off** until the host sets `" + id + "`."
	}
}
