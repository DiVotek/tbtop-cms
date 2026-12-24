// Package features names what the cms can do, for the catalogue agents read
// in the tbtop-cms-go skill (skills/tbtop-cms-go/features).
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
// An area is a file here. Longer advice goes in notes/{area}.md: under a
// "## {feature name}" heading for one feature, before the first heading for
// the whole area. The catalogue prints it in place, and never writes the file.
//
// Write a note only when an agent would get it wrong without one: an order
// that matters, a limit the names do not show, the call to use instead of the
// obvious one. A note that repeats the Why or a doc comment is left out, and
// what is said here is not said again in SKILL.md. The test also fails when
// SKILL.md or an area's file grows past its limit of lines.
package features

import "embed"

// Notes are the hand-written texts, one file per area that has any.
//
//go:embed notes
var Notes embed.FS

// Area is a file of the catalogue.
type Area struct {
	// Key names the file: features/{key}.md.
	Key   string
	Title string
	// Everyday areas are what most tasks on a site touch. The others are set
	// up once: the skill only names their features.
	Everyday bool
	Features []Feature
}

// Feature is one thing a site can have.
type Feature struct {
	Name string
	// Why is what a site gets from it, in a sentence.
	Why string
	// Switch is the handle that turns it on or off; "" for one that is
	// always there. It is one of the feature's handles.
	Switch string
	// Handles are what the feature is made of. A trailing * takes every
	// handle that starts so and that no feature names in full.
	//
	//	Config.SEO.RobotsDisallow   a field of cms.Config
	//	seo.og.color                a setting
	//	cms:doctor                  a command
	//	page:cms.redirects          an admin page
	//	OGImaged                    an exported interface
	//	PagesMax()                  a function
	//	CMS.Track()                 a method of the cms
	Handles []string
	// Parts split a feature too large to read as one.
	Parts []Feature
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
