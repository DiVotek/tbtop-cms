package cms

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/DiVotek/tbtop/packages/go/admin"
	"go.laravel.com/web"
)

func TestSafeHref(t *testing.T) {
	for href, want := range map[string]bool{
		"/about":                  true,
		"https://example.com":     true,
		"mailto:a@b.c":            true,
		"tel:+380":                true,
		"viber://chat?number=1":   true,
		"javascript:alert(1)":     false,
		" java\tscript:alert(1)":  false,
		"data:text/html,x":        false,
		"\x01javascript:alert(1)": false,
	} {
		if got := SafeHref(href); got != want {
			t.Errorf("SafeHref(%q) = %v, want %v", href, got, want)
		}
	}
}

func TestAcceptsMarkdown(t *testing.T) {
	for accept, want := range map[string]bool{
		"text/markdown":                             true,
		"text/markdown, text/html":                  true,
		"text/html, text/markdown":                  false,
		"text/html;q=0.5, text/markdown":            true,
		"text/markdown;q=0, */*":                    false,
		"text/html,application/xhtml+xml,*/*;q=0.8": false,
		"": false,
	} {
		if got := acceptsMarkdown(accept, false); got != want {
			t.Errorf("acceptsMarkdown(%q) = %v, want %v", accept, got, want)
		}
	}
	if acceptsMarkdown("text/markdown", true) {
		t.Error("an Inertia visit got markdown")
	}
}

func TestVerificationToken(t *testing.T) {
	for raw, want := range map[string]any{
		"abc-123_X=": "abc-123_X=",
		`<meta name="google-site-verification" content="tok" />`: "tok",
		`<meta name="msvalidate.01" content="tok" />`:            nil,
		"has space": nil,
	} {
		if got := verificationToken(raw, "google-site-verification"); got != want {
			t.Errorf("verificationToken(%q) = %v, want %v", raw, got, want)
		}
	}
}

type resolvingBlock struct{}

func (resolvingBlock) Kind() string                                { return "x" }
func (resolvingBlock) Form(*admin.S) []admin.Node                  { return nil }
func (resolvingBlock) Resolve(*ResolveContext, Input) (any, error) { return nil, nil }

type typedFields struct {
	Title string `json:"title"`
	Items []struct {
		Name string `json:"name"`
	} `json:"items"`
}

type typedBlock struct{}

func (typedBlock) Kind() string { return "typed" }
func (typedBlock) Form(s *admin.S) []admin.Node {
	return []admin.Node{s.Text("title"), s.Repeater("items").Fields(s.Text("name"))}
}
func (typedBlock) Resolve(*ResolveContext, typedFields) (map[string]string, error) { return nil, nil }

type typoBlock struct{}

func (typoBlock) Kind() string                                         { return "typo" }
func (typoBlock) Form(s *admin.S) []admin.Node                         { return []admin.Node{s.Text("heading")} }
func (typoBlock) Resolve(*ResolveContext, typedFields) (string, error) { return "", nil }

type badSignature struct{}

func (badSignature) Kind() string               { return "bad" }
func (badSignature) Form(*admin.S) []admin.Node { return nil }
func (badSignature) Resolve(Input) (any, error) { return nil, nil }

type ptrResolve struct{}

func (ptrResolve) Kind() string                                 { return "ptr" }
func (ptrResolve) Form(*admin.S) []admin.Node                   { return nil }
func (*ptrResolve) Resolve(*ResolveContext, Input) (any, error) { return nil, nil }

func TestABlockResolveIsFoundAtStart(t *testing.T) {
	site, err := build(Config{Blocks: []Block{resolvingBlock{}, typedBlock{}}})
	if err != nil {
		t.Fatal(err)
	}
	if r := site.blocks["typed"].resolver; r == nil || r.In.Name() != "typedFields" || r.Out.String() != "map[string]string" {
		t.Fatalf("typed resolver = %+v", r)
	}
	for block, want := range map[Block]string{
		badSignature{}: "block [bad]: Resolve is func(cms.Input) (interface {}, error), want func(rc *cms.ResolveContext, in YourFields)",
		ptrResolve{}:   "block [ptr]: Resolve has a pointer receiver; register &ptrResolve{}",
		typoBlock{}:    `block [typo]: typedFields.Title (json "title") is not a field of its form (heading)`,
	} {
		_, err := build(Config{Blocks: []Block{block}})
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%T: error %v, want %q", block, err, want)
		}
	}
	if _, err := build(Config{Blocks: []Block{&ptrResolve{}}}); err != nil {
		t.Errorf("a pointer block with a pointer Resolve: %v", err)
	}
}

type listBlock struct{}

func (listBlock) Kind() string { return "list" }
func (listBlock) Form(s *admin.S) []admin.Node {
	return []admin.Node{s.Text("title"), s.Repeater("items").Fields(s.Text("name"))}
}
func (listBlock) Resolve(_ *ResolveContext, in typedFields) ([]string, error) {
	out := []string{in.Title}
	for _, item := range in.Items {
		out = append(out, item.Name)
	}
	if in.Title == "" {
		return nil, nil
	}

	return out, nil
}

func TestATypedResolveDecodesItsInputAndSkipsAnEmptyResult(t *testing.T) {
	site, err := build(Config{Blocks: []Block{listBlock{}}})
	if err != nil {
		t.Fatal(err)
	}
	rc := site.newResolveContext(context.Background(), Locales{Locale: "en"}, time.Now())
	entry := site.blocks["list"]
	props, skip, err := rc.resolveBlock(entry, nil, Input{"title": "T", "items": []any{map[string]any{"name": "a"}}})
	if err != nil || skip || fmt.Sprint(props["value"]) != "[T a]" {
		t.Fatalf("props %v skip %v err %v", props, skip, err)
	}
	// items do not decode: the title still does.
	props, _, _ = rc.resolveBlock(entry, nil, Input{"title": "T", "items": "junk"})
	if fmt.Sprint(props["value"]) != "[T]" {
		t.Fatalf("lenient decode: %v", props)
	}
	if _, skip, err := rc.resolveBlock(entry, nil, Input{}); !skip || err != nil {
		t.Fatalf("an empty result is not skipped: %v %v", skip, err)
	}
}

func TestABlockWithoutALabelShowsItsKindAsWords(t *testing.T) {
	if got := (&blockEntry{kind: "productSpotlight", block: typedBlock{}}).label(); got != "Product Spotlight" {
		t.Errorf("label = %q", got)
	}
}

type stars struct{}

func (stars) Kind() string                                     { return "stars" }
func (stars) Field(s *admin.S, name string) *admin.SliderField { return s.Slider(name) }
func (stars) Resolve(_ *ResolveContext, v Value, _ admin.Field) (int, error) {
	var n int
	err := v.Bind(&n)

	return min(n, 5), err
}

type untypedStars struct{ stars }

func (untypedStars) Kind() string                                  { return "bad" }
func (untypedStars) Resolve(_ *ResolveContext, v any) (int, error) { return 0, nil }

func TestAFieldTypeBuildsTypedFieldsAndChecksItsMethodsAtStart(t *testing.T) {
	site, err := build(Config{FieldTypes: []FieldType{stars{}}})
	if err != nil {
		t.Fatal(err)
	}
	if got := site.fieldTypes["stars"].Value.String(); got != "int" {
		t.Errorf("value type = %s", got)
	}
	f := Field[stars](admin.NewS(nil), "rating").Label("Rating").Required()
	if f.Option(FieldMarker) != "stars" || f.LabelText() != "Rating" {
		t.Errorf("field = %v %q", f.Option(FieldMarker), f.LabelText())
	}
	_, err = build(Config{FieldTypes: []FieldType{untypedStars{}}})
	if err == nil || !strings.Contains(err.Error(), "field type [bad]: Resolve is func(*cms.ResolveContext, interface {}) (int, error)") {
		t.Errorf("err = %v", err)
	}
}

// starsPicker's editor shows its field as a new select, not the slider changed.
type starsPicker struct{ stars }

func (starsPicker) Kind() string { return "starsPicker" }
func (starsPicker) Editor(f admin.Field, _ *EditorContext) admin.Field {
	return admin.NewS(nil).Select(f.FieldName())
}

func TestAnEditorsNewFieldTakesItsPlaceAtAnyDepth(t *testing.T) {
	site, err := build(Config{FieldTypes: []FieldType{starsPicker{}}})
	if err != nil {
		t.Fatal(err)
	}
	s := admin.NewS(nil)
	nodes := site.renamedForm([]admin.Node{
		Field[starsPicker](s, "top"),
		s.Section(Field[starsPicker](s, "inSection")),
		s.Repeater("rows").Fields(Field[starsPicker](s, "inRow")),
	}, func(name string) string { return "block_1_" + name }, &EditorContext{})
	fields := admin.FieldsByKey(nodeList(nodes), "")
	for _, key := range []string{"block_1_top", "block_1_inSection", "block_1_rows.*.inRow"} {
		if _, ok := fields[key].(*admin.SelectField); !ok {
			t.Errorf("%s = %T, want the editor's select", key, fields[key])
		}
	}
}

type note struct {
	Text string `json:"text"`
}

func (note) Rules() map[string][]string { return nil }

type noteForm struct{ Accepts[note] }

func (noteForm) Kind() string                              { return "noteForm" }
func (noteForm) Form(s *admin.S) []admin.Node              { return []admin.Node{s.Text("text")} }
func (noteForm) Handle(*SubmitContext, Input, *note) error { return nil }

// wrongHandle takes the request by value: it would never be called.
type wrongHandle struct{ Accepts[note] }

func (wrongHandle) Kind() string                             { return "wrongHandle" }
func (wrongHandle) Form(s *admin.S) []admin.Node             { return nil }
func (wrongHandle) Handle(*SubmitContext, Input, note) error { return nil }

type wrongCheck struct{ Accepts[note] }

func (wrongCheck) Kind() string                             { return "wrongCheck" }
func (wrongCheck) Form(s *admin.S) []admin.Node             { return nil }
func (wrongCheck) Check(*SubmitContext, Input, *note) error { return nil }

type handleWithoutRequest struct{}

func (handleWithoutRequest) Kind() string                              { return "noRequest" }
func (handleWithoutRequest) Form(s *admin.S) []admin.Node              { return nil }
func (handleWithoutRequest) Handle(*SubmitContext, Input, *note) error { return nil }

type fileNote struct {
	Text string `json:"text"`
	Docs []struct {
		File *web.Upload `json:"file"`
	} `json:"docs"`
}

func (fileNote) Rules() map[string][]string { return nil }

// lostFile takes a file and leaves the submission to the inbox, which keeps none.
type lostFile struct{ Accepts[fileNote] }

func (lostFile) Kind() string                 { return "lostFile" }
func (lostFile) Form(s *admin.S) []admin.Node { return nil }

type keptFile struct{ lostFile }

func (keptFile) Kind() string                                  { return "keptFile" }
func (keptFile) Handle(*SubmitContext, Input, *fileNote) error { return nil }

func TestAFormBlocksHooksAreCheckedAtStart(t *testing.T) {
	if _, err := build(Config{Blocks: []Block{noteForm{}, keptFile{}}}); err != nil {
		t.Fatal(err)
	}
	for block, want := range map[Block]string{
		wrongHandle{}:          "block [wrongHandle]: Handle is func(*cms.SubmitContext, cms.Input, cms.note) error, want func(*cms.SubmitContext, cms.Input, *cms.note) error",
		wrongCheck{}:           "block [wrongCheck]: Check is func(*cms.SubmitContext, cms.Input, *cms.note) error, want func(*cms.SubmitContext, cms.Input, *cms.note) (validation.Errors, error)",
		handleWithoutRequest{}: "block [noRequest]: Handle needs a request: embed cms.Accepts[YourRequest]",
		lostFile{}:             "block [lostFile]: cms.fileNote.Docs.File is a file and the block has no Handle: the inbox does not keep files, so it would be lost; store it in a Handle, func(*cms.SubmitContext, cms.Input, *cms.fileNote) error",
	} {
		_, err := build(Config{Blocks: []Block{block}})
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%T: error %v, want %q", block, err, want)
		}
	}
}

func TestThePanelLooksLikePHPsUnlessTheHostSetsIt(t *testing.T) {
	site, err := build(Config{})
	if err != nil {
		t.Fatal(err)
	}
	bare := &admin.Panel{}
	set := &admin.Panel{Brand: "Shop", Navigation: admin.NavSidebar, Appearance: admin.Appearance{Density: admin.DensityDefault}}
	for _, p := range []*admin.Panel{bare, set} {
		if err := site.ExtendPanel(p); err != nil {
			t.Fatal(err)
		}
	}
	if bare.Brand != "TableTop CMS" || bare.Navigation != admin.NavTopbarSidebar || bare.Appearance.Density != admin.DensityCompact || bare.Appearance.MaxContentWidth != admin.SizeFull {
		t.Errorf("bare panel = %q %q %+v", bare.Brand, bare.Navigation, bare.Appearance)
	}
	if set.Brand != "Shop" || set.Navigation != admin.NavSidebar || set.Appearance.Density != admin.DensityDefault {
		t.Errorf("the host's settings were overridden: %q %q %+v", set.Brand, set.Navigation, set.Appearance)
	}
}
