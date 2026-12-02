package cms

import (
	"testing"

	"github.com/DiVotek/tbtop/packages/go/admin"
)

// The site never gets a settings group's secret: it is not among the fields
// a public group resolves.
func TestDataFieldsLeaveSecretsOut(t *testing.T) {
	s := admin.NewS(nil)
	fields := formFields([]admin.Node{
		s.Text("currency"), s.Password("api_key").Secret(), s.Password("pin"),
	})
	var names []string
	for _, f := range dataFields(fields) {
		names = append(names, f.FieldName())
	}
	if len(names) != 2 || names[0] != "currency" || names[1] != "pin" {
		t.Errorf("data fields = %v, want [currency pin]", names)
	}
}
