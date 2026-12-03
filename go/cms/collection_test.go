package cms

import (
	"strings"
	"testing"

	"github.com/DiVotek/tbtop/packages/go/admin"
)

// testCollection is a collection whose key, fields and overrides a test picks.
type testCollection struct {
	key, title, related string
	fields              func(s *admin.S) []admin.Node
}

func (c testCollection) Key() string   { return c.key }
func (c testCollection) Label() string { return c.key }
func (c testCollection) Fields(s *admin.S) []admin.Node {
	if c.fields == nil {
		return []admin.Node{s.Text("name")}
	}

	return c.fields(s)
}

type titledCollection struct{ testCollection }

func (c titledCollection) TitleField() string { return c.title }

type relatedCollection struct{ testCollection }

func (c relatedCollection) RelatedField() string { return c.related }

// Registration refuses what PHP's CollectionRegistry refuses: a collection
// field inside an entry (one picking its own collection would recurse on
// every render), keys that share an admin table, and a title or related
// field the form does not have.
func TestACollectionIsRefusedAsPHPRefusesIt(t *testing.T) {
	for name, c := range map[string]struct {
		cols []Collection
		want string
	}{
		"a collection field in an entry": {[]Collection{testCollection{key: "team", fields: func(s *admin.S) []admin.Node {
			return []admin.Node{s.Text("name"), CollectionPick(s, "mentors", "team")}
		}}}, "cannot hold another collection field"},
		"a collection field in an entry's repeater": {[]Collection{testCollection{key: "team", fields: func(s *admin.S) []admin.Node {
			return []admin.Node{s.Text("name"), s.Repeater("links").Fields(CollectionPick(s, "pick", "phones"))}
		}}}, "cannot hold another collection field"},
		"keys differing only by - and _":            {[]Collection{testCollection{key: "team-a"}, testCollection{key: "team_a"}}, "clashes with [team-a]"},
		"an unknown title field":                    {[]Collection{titledCollection{testCollection{key: "team", title: "nmae"}}}, "title field [nmae]"},
		"a related field that is not a pages field": {[]Collection{relatedCollection{testCollection{key: "team", related: "name"}}}, "related field [name]"},
	} {
		_, err := build(Config{Collections: c.cols})
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: err = %v, want %q", name, err, c.want)
		}
	}

	ok := relatedCollection{testCollection{key: "team", related: "pages", fields: func(s *admin.S) []admin.Node {
		return []admin.Node{s.Text("name"), Field[Pages](s, "pages")}
	}}}
	if _, err := build(Config{Collections: []Collection{ok, relatedCollection{testCollection{key: "plain"}}}}); err != nil {
		t.Fatal(err)
	}
}

type pickBlock struct{ translatable bool }

func (pickBlock) Kind() string { return "picks" }
func (b pickBlock) Form(s *admin.S) []admin.Node {
	pick := CollectionPick(s, "items", "phones").Label("Phones")
	if b.translatable {
		pick.Translatable()
	}

	return []admin.Node{pick}
}

// A translatable collection field is refused, as PHP throws: its stored pick
// would be a per-locale map the collection_value rule never accepts, so the
// block could never be saved.
func TestATranslatableCollectionFieldIsRefused(t *testing.T) {
	if _, err := build(Config{Blocks: []Block{pickBlock{translatable: true}}}); err == nil || !strings.Contains(err.Error(), "not translatable") {
		t.Errorf("err = %v", err)
	}
	if _, err := build(Config{Blocks: []Block{pickBlock{}}}); err != nil {
		t.Fatal(err)
	}
}
