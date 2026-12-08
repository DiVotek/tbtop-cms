package tests

import (
	"fmt"
	"os"
	"strings"
	"testing"
)

// TestMain stops a test binary that a command started again as the app
// (`feature.test migrate --force`): go test passes only -test.* flags, so a
// first argument that is not a flag is a command. Without this, such a child
// runs every test again and each one can start another child.
func TestMain(m *testing.M) {
	if len(os.Args) > 1 && !strings.HasPrefix(os.Args[1], "-") {
		fmt.Fprintf(os.Stderr, "the test binary was started as a command: %v\n", os.Args[1:])
		os.Exit(3)
	}
	os.Exit(m.Run())
}

// cms:install without --skip-migrations under go test starts no child
// process: the test binary would take `migrate` for an argument and run all
// the tests again, each calling cms:install. RefreshDatabase has migrated.
func TestInstallUnderGoTestStartsNoChildProcess(t *testing.T) {
	client := newClient(t)
	client.Command("cms:install").AssertSuccessful().
		AssertErrorOutputContains("Skipped the migrations under go test").
		AssertErrorOutputContains("Seeded languages: en; created system pages: home, error_4xx, error_5xx.")
}
