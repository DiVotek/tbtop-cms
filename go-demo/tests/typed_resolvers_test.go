package tests

import (
	"strings"
	"testing"
	"time"

	"github.com/DiVotek/tbtop-cms/go/cms"

	"demo/host"
)

// reviewFields and review are a typed ResolveEntry's input and entry.
type reviewFields struct {
	Author string `json:"author"`
}

type review struct {
	Byline string `json:"byline"`
}

type typedReviews struct{ host.Reviews }

func (typedReviews) ResolveEntry(_ *cms.ResolveContext, in reviewFields) (review, error) {
	return review{Byline: "— " + strings.ToUpper(in.Author)}, nil
}

// A collection's typed ResolveEntry is what a collection field hands the
// site, with the entry's id added.
func TestATypedResolveEntryShapesTheEntries(t *testing.T) {
	var input goldenInput
	readJSON(t, fixtures+"/landing/input.json", &input)
	now, _ := time.Parse(time.RFC3339, input.Now)
	client := newClientOn(t, "storage/testing.sqlite", func(c *cms.Config) {
		c.Collections = []cms.Collection{typedReviews{}}
	})
	client.TravelTo(now)
	seed(t, client, input)
	insertEntry(t, client, "reviews", "published", 1, map[string]any{"author": "Ada"})
	placeTestimonials(t, client, map[string]any{"mode": "all"})

	elements := inertiaProps(t, client, "/about-us")["render"].(map[string]any)["elements"].(map[string]any)
	reviews := elements["t1"].(map[string]any)["props"].(map[string]any)["reviews"].([]any)
	if len(reviews) != 1 {
		t.Fatalf("reviews = %v", reviews)
	}
	entry := reviews[0].(map[string]any)
	if entry["byline"] != "— ADA" || entry["id"] == nil || len(entry) != 2 {
		t.Errorf("entry = %v", entry)
	}
}
