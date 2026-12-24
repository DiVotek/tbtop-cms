package blocks_test

import (
	"os"
	"testing"

	"github.com/DiVotek/tbtop-cms/go/cms"
	"github.com/DiVotek/tbtop-cms/go/cms/blocks"
)

// The stock blocks' types file is what cms:blocks:types writes for them
// (resources/js/cms/blocks.generated.ts, recorded from PHP first).
func TestTheStockBlocksTypesFileIsGenerated(t *testing.T) {
	site := cms.New(cms.Config{Blocks: []cms.Block{blocks.Hero{}, blocks.ContactForm{}}})
	files, _, err := site.BlockTypes(t.TempDir() + "/blocks.generated.ts")
	if err != nil {
		t.Fatal(err)
	}
	want, err := os.ReadFile("../../../resources/js/cms/blocks.generated.ts")
	if err != nil {
		t.Fatal(err)
	}
	if files[0].Contents != string(want) {
		t.Errorf("blocks.generated.ts differs from cms:blocks:types:\n%s", files[0].Contents)
	}
}
