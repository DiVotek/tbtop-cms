package blocks_test

import (
	"os"
	"strings"
	"testing"

	"github.com/DiVotek/tbtop-cms/go/cms"
	"github.com/DiVotek/tbtop-cms/go/cms/blocks"
)

// The stock blocks' types file is PHP's: only the first line (each port's
// command) and the form-block note (it names PHP's FormActionBinder) differ.
func TestTheStockBlocksTypesFileIsPHPs(t *testing.T) {
	site := cms.New(cms.Config{Blocks: []cms.Block{blocks.Hero{}, blocks.ContactForm{}}})
	files, _, err := site.BlockTypes(t.TempDir() + "/blocks.generated.ts")
	if err != nil {
		t.Fatal(err)
	}
	want, err := os.ReadFile("../../../resources/js/cms/blocks.generated.ts")
	if err != nil {
		t.Fatal(err)
	}
	normal := func(s string) string {
		_, rest, _ := strings.Cut(s, "\n")
		var lines []string
		for _, line := range strings.Split(rest, "\n") {
			if !strings.HasPrefix(line, "// action/honeypotField") {
				lines = append(lines, line)
			}
		}

		return strings.Join(lines, "\n")
	}
	if normal(files[0].Contents) != normal(string(want)) {
		t.Errorf("blocks.generated.ts differs from PHP's:\n%s", files[0].Contents)
	}
}
