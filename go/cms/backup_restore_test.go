package cms

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/yeka/zip"
)

// cms:restore writes back only the archive's files under a media disk's
// folder: an entry that climbs out, or another folder of the app, is skipped.
func TestRestoreWritesOnlyMediaFiles(t *testing.T) {
	var buf bytes.Buffer
	w := zip.NewWriter(&buf)
	for _, name := range []string{"storage/app/public/media/a.txt", "storage/app/private/secret.txt", "storage/app/public/../../../evil.txt", "db-dumps/sqlite-default-database.sqlite"} {
		f, err := w.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = f.Write([]byte(name))
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	r, err := zip.NewReader(bytes.NewReader(buf.Bytes()), int64(buf.Len()))
	if err != nil {
		t.Fatal(err)
	}
	base := t.TempDir()
	n, err := restoreFiles(r.File, "", base, []string{filepath.Join(base, "storage/app/public")})
	if err != nil || n != 1 {
		t.Fatalf("restored %d, %v; want the one media file", n, err)
	}
	// Readable by a web server that runs as another user.
	if info, err := os.Stat(filepath.Join(base, "storage/app/public/media/a.txt")); err != nil || info.Mode().Perm() != 0o644 {
		t.Errorf("the media file: %v, %v; want mode 0644", info, err)
	}
	if left, _ := filepath.Glob(filepath.Join(base, "storage/app/public/media/.cms-restore-*")); len(left) > 0 {
		t.Errorf("left behind: %v", left)
	}
	for _, name := range []string{"storage/app/private/secret.txt", "evil.txt", "../evil.txt"} {
		if _, err := os.Stat(filepath.Join(base, name)); err == nil {
			t.Errorf("%s was written", name)
		}
	}
}
