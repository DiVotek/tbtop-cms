package cms

import "testing"

// A stored key no field declares is kept on write but not shown: an agent
// that sends back what it read would be refused for it.
func TestPresentShowsOnlyDeclaredKeysAndOverlayKeepsTheRest(t *testing.T) {
	fs := apiTypeFields{{key: "title", kind: "text", translatable: true}}
	stored := map[string]any{"title": map[string]any{"en": "Hi"}, "_linksBeforeMigration20261001": []any{1}}
	if shown := fs.present(stored); len(shown) != 1 || shown["title"] == nil {
		t.Errorf("present = %v", shown)
	}
	written := fs.overlay(cloneMap(stored), map[string]any{"title": map[string]any{"en": "Hello"}})
	if written["_linksBeforeMigration20261001"] == nil || asMap(written["title"])["en"] != "Hello" {
		t.Errorf("overlay = %v", written)
	}
}
