package cms

import "testing"

// Names sort as PHP strnatcasecmp sorts them.
func TestNaturalCompareFold(t *testing.T) {
	for _, c := range []struct {
		a, b string
		want int
	}{
		{"item 2", "item 10", -1},
		{"Item 10", "item 2", 1},
		{"Apple", "apple", 0},
		{"a", "B", -1},
		{"post 007", "post 7", 0},
		{"post", "post 1", -1},
		{"Київ", "київ 2", -1},
	} {
		if got := naturalCompareFold(c.a, c.b); got != c.want {
			t.Errorf("naturalCompareFold(%q, %q) = %d, want %d", c.a, c.b, got, c.want)
		}
	}
}
