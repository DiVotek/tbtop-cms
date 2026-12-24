// Package features names what the cms can do, for the catalogue agents read
// in the tbtop-cms-go skill (skills/tbtop-cms-go/features.md) and for the
// command cms:features.
//
// The code knows every handle a site can use (a Config field, a setting, a
// command, an admin page, an exported interface or function), not which of
// them make one feature or why a site would want it: that is written here.
// A test in the cms package (features_test.go) fails when a handle belongs to
// no feature, and when the catalogue is stale:
//
//	UPDATE_FEATURES=1 go test ./cms -run TestFeatures
//
// Exported structs, func types, constants and variables are not checked, nor
// are the methods of types other than CMS.
//
// The catalogue is a line per feature that sends the reader to the code: the
// code and its doc comments are the reference, so nothing they say is said
// here. Write a Note only when an agent would get it wrong without one: a
// limit the names do not show, the call to use instead of the obvious one.
// The test also fails when SKILL.md or the catalogue grows past its limit of
// lines.
package features

import "strings"

// Area is a section of the catalogue, and a file here.
type Area struct {
	Title string
	// Everyday areas are what most tasks on a site touch. The others are set
	// up once.
	Everyday bool
	Features []Feature
}

// Feature is one thing a site can have.
type Feature struct {
	Name string
	// Why is what a site gets from it, in a sentence.
	Why string
	// File is the file of the cms package to read first. It names at least
	// one of the feature's handles; for a feature without any (scheduled
	// publishing is two fields of a page) only that it exists is checked.
	File string
	// Note is what an agent gets wrong without it; most features have none.
	Note string
	// Switch is the handle that turns it on or off; "" for one that is
	// always there. It is one of the feature's handles.
	Switch string
	// Handles are what the feature is made of. A trailing * takes every
	// handle that starts so and that no feature names in full. The catalogue
	// prints the first that is code, a field or a command.
	//
	//	Config.SEO.RobotsDisallow   a field of cms.Config
	//	seo.og.color                a setting
	//	cms:doctor                  a command
	//	page:cms.redirects          an admin page
	//	OGImaged                    an exported interface
	//	PagesMax()                  a function
	//	CMS.Track()                 a method of the cms
	Handles []string
	// Parts split a large feature.
	Parts []Feature
}

// SwitchedOff reports a switch that takes the feature away when it is set:
// a Config field named Off or Disable….
func (f Feature) SwitchedOff() bool {
	name := f.Switch[strings.LastIndex(f.Switch, ".")+1:]

	return strings.HasPrefix(f.Switch, "Config.") && (name == "Off" || strings.HasPrefix(name, "Disable"))
}

// Areas are the catalogue, in the order the skill lists them.
var Areas = []Area{blocks, pages, seo, redirects, ai, forms, notifications, analytics, access, api, operations, setup}

// Plumbing are exported names that are no feature of their own: what the
// host's wiring calls, and helpers other packages of ours build screens with.
var Plumbing = []string{
	"New()", "From()", "CMS.Register()", "CMS.ExtendPanel()", "CMS.Migrations()", "CMS.Show()", "CMS.Submit()", "CMS.Skills()",
	"CMS.BlockKinds()", "CMS.PageTypeKeys()", "FluentField", "FieldTypeOf",
	"NewValue()", "IsBlank()", "PHPString()", "Truthy()", "ParseLink()", "Obj()",
	"EditForm()", "ModalFooter()", "RowButton()", "RowConfirm()", "RowDelete()",
}
