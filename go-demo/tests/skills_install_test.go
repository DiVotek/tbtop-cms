package tests

import (
	"os"
	"path/filepath"
	"testing"
)

// The cms ships its agent skill to the admin's skills:install, next to the
// admin's own.
func TestSkillsInstallWritesTheCmsSkill(t *testing.T) {
	dir := t.TempDir()
	newClient(t).CommandArgs([]string{"skills:install", "--dir", dir}).AssertSuccessful()

	for _, skill := range []string{"tbtop-admin-go", "tbtop-cms-go", "tbtop-cms-content", "tbtop-cms-analytics"} {
		if _, err := os.Stat(filepath.Join(dir, skill, "SKILL.md")); err != nil {
			t.Errorf("%s is not installed: %v", skill, err)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "tbtop-cms-go", "features", "seo.md")); err != nil {
		t.Errorf("the feature catalogue is not installed: %v", err)
	}
}
