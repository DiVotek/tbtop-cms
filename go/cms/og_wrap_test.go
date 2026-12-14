package cms

import (
	"strings"
	"testing"
)

// wrap keeps each line within the width, stops at max lines with … and
// never breaks a word.
func TestOGWrapFitsLinesAndEllipsizesTheLast(t *testing.T) {
	r, err := newOGRenderer(nil)
	if err != nil {
		t.Fatal(err)
	}
	title := "Карпати вночі: сім місць, щоб побачити зорі, і ще кілька слів, які вже не влазять у три рядки заголовка"
	lines := r.wrap(title, 64, 700, 3, "700")
	if len(lines) != 3 || !strings.HasSuffix(lines[2], "…") {
		t.Fatalf("lines = %q, want 3 ending in …", lines)
	}
	if got := strings.Join(lines, " "); !strings.HasPrefix(title, strings.TrimSuffix(got, "…")) {
		t.Errorf("the lines %q are not the title's words in order", lines)
	}
	if short := r.wrap("Home", 64, 700, 3); len(short) != 1 || short[0] != "Home" {
		t.Errorf("a short title = %q", short)
	}
	if long := r.wrap("Supercalifragilisticexpialidocious word", 64, 200, 2); long[0] != "Supercalifragilisticexpialidocious" {
		t.Errorf("a word wider than the line was broken: %q", long)
	}
	if none := r.wrap("   ", 64, 700, 3); none != nil {
		t.Errorf("blank text = %q", none)
	}
}
