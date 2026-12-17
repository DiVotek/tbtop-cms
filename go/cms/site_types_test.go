package cms

import (
	"strings"
	"testing"

	"github.com/DiVotek/tbtop/packages/go/admin"
)

// headerLayout has a typed ResolveData and a block list.
type headerLayout struct{}

type headerFields struct {
	Phone string `json:"phone"`
}

type headerData struct {
	Phone   string  `json:"phone"`
	Tel     *string `json:"tel"`
	Banner  string  `json:"banner"`
	Private string  `json:"-"`
}

func (headerLayout) Key() string   { return "header" }
func (headerLayout) Label() string { return "Header" }
func (headerLayout) Fields(s *admin.S) []admin.Node {
	return []admin.Node{s.Text("phone"), Blocks("banner")}
}
func (headerLayout) ResolveData(_ *ResolveContext, in headerFields) (headerData, error) {
	return headerData{Phone: in.Phone}, nil
}

// looseLayout returns a map of anything: its data is unknown, with a warning.
type looseLayout struct{}

func (looseLayout) Key() string                  { return "loose" }
func (looseLayout) Label() string                { return "Loose" }
func (looseLayout) Fields(*admin.S) []admin.Node { return nil }
func (looseLayout) ResolveData(*ResolveContext, Input) (map[string]any, error) {
	return nil, nil
}

type shopGroup struct{}

func (shopGroup) Key() string   { return "shop" }
func (shopGroup) Label() string { return "Shop" }
func (shopGroup) Public() bool  { return true }
func (shopGroup) Fields(s *admin.S) []admin.Node {
	return []admin.Node{s.Text("currency"), s.Number("free_from"), s.Password("api_key").Secret()}
}

type hiddenGroup struct{}

func (hiddenGroup) Key() string                    { return "hidden" }
func (hiddenGroup) Label() string                  { return "Hidden" }
func (hiddenGroup) Fields(s *admin.S) []admin.Node { return []admin.Node{s.Text("token")} }

type teamCollection struct{}

type member struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Role string `json:"role,omitempty"`
}

func (teamCollection) Key() string                    { return "team" }
func (teamCollection) Label() string                  { return "Team" }
func (teamCollection) Fields(s *admin.S) []admin.Node { return []admin.Node{s.Text("name")} }
func (teamCollection) ResolveEntry(*ResolveContext, Input) (member, error) {
	return member{}, nil
}

func TestTheSiteFileTypesLayoutsCollectionsSettingsAndTheCmsProp(t *testing.T) {
	site, err := build(Config{
		Layouts:        []Layout{headerLayout{}, looseLayout{}},
		SettingsGroups: []SettingsGroup{shopGroup{}, hiddenGroup{}},
		Collections:    []Collection{teamCollection{}},
		SystemPages:    []SystemPage{{Key: "cart", Name: "Cart"}, {Key: "receipt", Name: "Receipt", NoURL: true}},
		PageTypes:      DefaultPageTypes(),
		SchemaTypes:    DefaultSchemaTypes(),
	})
	if err != nil {
		t.Fatal(err)
	}
	g := &zodGen{c: site}
	got := g.siteFile()
	for _, want := range []string{
		// the default shell, by its fields
		"export const shellLayoutData = z.object({\n    header_links: z.array(",
		"    copyright: z.string().nullable(),\n});",
		// a typed ResolveData; the block list replaces its field of the same name
		"export const headerLayoutData = z.object({\n    phone: z.string(),\n    tel: z.string().nullable(),\n    banner: renderSpec,\n});",
		"export const looseLayoutData = z.record(z.string(), z.unknown());",
		`export const cmsLayout = z.discriminatedUnion("key", [z.object({ key: z.literal("shell"), data: shellLayoutData }), z.object({ key: z.literal("header"), data: headerLayoutData })`,
		// a typed ResolveEntry: the cms's numeric id wins over the struct's
		"export const teamEntry = z.object({\n    id: z.number(),\n    name: z.string(),\n    role: z.string().optional(),\n});",
		"export const phonesEntry = z.object({\n    id: z.number(),\n    number: z.string().nullable(),\n});",
		// a public group without its Secret() field; a private group not at all
		"export const shopSettings = z.object({\n    currency: z.string().nullable(),\n    free_from: z.number().nullable(),\n});",
		"    shop: ShopSettings;\n",
		`"site.contacts.socials": { label: string; name: string | null; href: string }[];`,
		`export type SystemPageKey = "home" | "cart";`,
		"shell: Extract<CmsLayout, { key: \"shell\" }>;",
		// the hooks a site reads them with
		`import { usePage } from "@inertiajs/react";`,
		"export function useSystemPath(key: SystemPageKey): string | null {\n    return useCms().systemPages[key] ?? null;\n}",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("cms.generated.ts lacks\n%s\n---\n%s", want, got)
		}
	}
	for _, absent := range []string{"api_key", "hidden", "token", "Private", "receipt"} {
		if strings.Contains(got, absent) {
			t.Errorf("cms.generated.ts has %q", absent)
		}
	}
	if len(g.warnings) != 1 || !strings.Contains(g.warnings[0], "Layout [loose]: ResolveData returns map[string]interface {}") {
		t.Errorf("warnings = %v", g.warnings)
	}
	if pages := g.pagesFile(); !strings.Contains(pages, "layout: cmsLayout.nullable(),") || !strings.Contains(pages, `import { cmsLayout } from "./cms.generated";`) {
		t.Errorf("pages.generated.ts does not type page.layout:\n%s", pages)
	}
}

type badDataLayout struct{ headerLayout }

func (badDataLayout) Key() string { return "bad" }
func (badDataLayout) ResolveData(*ResolveContext, Input) ([]string, error) {
	return nil, nil
}

type strayFieldLayout struct{ headerLayout }

type strayFields struct {
	Phone string `json:"phone"`
	Email string `json:"email"`
}

func (strayFieldLayout) Key() string { return "stray" }
func (strayFieldLayout) ResolveData(*ResolveContext, strayFields) (headerData, error) {
	return headerData{}, nil
}

type badEntryCollection struct{ teamCollection }

func (badEntryCollection) ResolveEntry(Input) (member, error) { return member{}, nil }

func TestATypedResolveDataAndResolveEntryAreCheckedAtStart(t *testing.T) {
	for _, c := range []struct {
		cfg  Config
		want string
	}{
		{Config{Layouts: []Layout{badDataLayout{}}}, "layout [bad]: ResolveData returns []string, want func(rc *cms.ResolveContext"},
		{Config{Layouts: []Layout{strayFieldLayout{}}}, `layout [stray]: strayFields.Email (json "email") is not a field of its form (phone, banner)`},
		{Config{Collections: []Collection{badEntryCollection{}}}, "collection [team]: ResolveEntry is func(cms.Input) (cms.member, error), want"},
	} {
		if _, err := build(c.cfg); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("err = %v, want %s", err, c.want)
		}
	}
}
