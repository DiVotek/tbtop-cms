package cms

import (
	"os"
	"strings"
	"testing"

	"github.com/DiVotek/tbtop/packages/go/admin"
)

// The PHP test page types (tests/Fixtures/*PageType.php), as a Go host
// writes them.
type eventType struct{}

func (eventType) Key() string { return "event" }
func (eventType) Fields(s *admin.S) []admin.Node {
	return []admin.Node{s.Text("venue").Label("Venue").Translatable(), s.Number("capacity").Label("Capacity").Rules("integer")}
}

type concertType struct{}

func (concertType) Key() string  { return "concert" }
func (concertType) Base() string { return "event" }
func (concertType) Fields(s *admin.S) []admin.Node {
	return []admin.Node{s.Text("artist").Label("Artist")}
}
func (concertType) ResolveFields(rc *ResolveContext, in Input) (map[string]any, error) {
	return map[string]any{"artist": in["artist"]}, nil
}

type festivalType struct{}

func (festivalType) Key() string  { return "festival" }
func (festivalType) Base() string { return "event" }
func (festivalType) Fields(s *admin.S) []admin.Node {
	return []admin.Node{s.Text("headliner").Label("Headliner").Required()}
}

type gigFields struct {
	Band    *string `json:"band"`
	SoldOut bool    `json:"soldOut"`
}

type gigType struct{}

func (gigType) Key() string                    { return "gig" }
func (gigType) Base() string                   { return "event" }
func (gigType) Fields(s *admin.S) []admin.Node { return []admin.Node{s.Text("band").Label("Band")} }
func (gigType) ResolveFields(_ *ResolveContext, in Input) (gigFields, error) {
	band, _ := in["band"].(string)
	if band == "" {
		return gigFields{SoldOut: true}, nil
	}

	return gigFields{Band: &band}, nil
}

type specialistType struct{}

func (specialistType) Key() string  { return "specialist" }
func (specialistType) Base() string { return "article" }
func (specialistType) Fields(s *admin.S) []admin.Node {
	return []admin.Node{
		PagesOf(Field[Pages](s, "services"), "article/legal_service").Label("Services"),
		s.Text("bio").Label("Bio"),
	}
}

type specialistCard struct {
	Name string  `json:"name"`
	Bio  *string `json:"bio"`
}

type legalServiceFields struct {
	Specialists     []PageRef        `json:"specialists"`
	SpecialistCards []specialistCard `json:"specialistCards"`
}

type legalServiceType struct{}

func (legalServiceType) Key() string                  { return "legal_service" }
func (legalServiceType) Base() string                 { return "article" }
func (legalServiceType) Fields(*admin.S) []admin.Node { return nil }
func (legalServiceType) ResolveFields(*ResolveContext, Input) (legalServiceFields, error) {
	return legalServiceFields{}, nil
}

// withoutHeader drops the first line, which names each port's command.
func withoutHeader(s string) string {
	_, rest, _ := strings.Cut(s, "\n")

	return rest
}

// goOnly undoes what the Go generator adds over PHP's: page.layout typed by
// the generated layouts (cms.generated.ts) instead of a loose record.
var goOnly = strings.NewReplacer(
	"import { cmsLayout } from \"./cms.generated\";\n", "",
	"layout: cmsLayout.nullable(),", "layout: z.object({ key: z.string(), data: z.record(z.string(), z.unknown()) }).nullable(),",
)

func samePHP(t *testing.T, got, phpFile string) {
	t.Helper()
	got = goOnly.Replace(got)
	want, err := os.ReadFile(phpFile)
	if err != nil {
		t.Fatal(err)
	}
	if withoutHeader(got) != withoutHeader(string(want)) {
		t.Errorf("pages.generated.ts differs from PHP's %s:\n%s", phpFile, got)
	}
}

func TestThePageTypesFileIsPHPs(t *testing.T) {
	site, err := build(Config{PageTypes: DefaultPageTypes(), SchemaTypes: DefaultSchemaTypes()})
	if err != nil {
		t.Fatal(err)
	}
	samePHP(t, (&zodGen{c: site}).pagesFile(), "../../resources/js/cms/pages.generated.ts")

	site, err = build(Config{PageTypes: append(DefaultPageTypes(), eventType{}, concertType{}, festivalType{}, gigType{}, specialistType{}, legalServiceType{}), SchemaTypes: DefaultSchemaTypes()})
	if err != nil {
		t.Fatal(err)
	}
	g := &zodGen{c: site}
	samePHP(t, g.pagesFile(), "../../resources/js/cms/testing/pages.generated.ts")
	if len(g.warnings) != 1 || !strings.Contains(g.warnings[0], "Page type [concert]: ResolveFields returns map[string]interface {}") {
		t.Errorf("warnings = %v", g.warnings)
	}
}

func TestATypedResolveFieldsIsCheckedAtStart(t *testing.T) {
	_, err := build(Config{PageTypes: []PageType{badFieldsType{}}})
	if err == nil || !strings.Contains(err.Error(), "page type [bad]: ResolveFields is func(cms.Input) (map[string]interface {}, error), want func(rc *cms.ResolveContext, in YourFields)") {
		t.Errorf("err = %v", err)
	}
}

type badFieldsType struct{}

func (badFieldsType) Key() string                                 { return "bad" }
func (badFieldsType) Fields(*admin.S) []admin.Node                { return nil }
func (badFieldsType) ResolveFields(Input) (map[string]any, error) { return nil, nil }

func TestATypedResolveFieldsResultIsPageFields(t *testing.T) {
	got, err := asFieldsMap(gigFields{SoldOut: true})
	if err != nil || got["soldOut"] != true || got["band"] != nil || len(got) != 2 {
		t.Errorf("fields = %v, %v", got, err)
	}
	if got, _ := asFieldsMap((*gigFields)(nil)); len(got) != 0 {
		t.Errorf("a nil result = %v", got)
	}
}
