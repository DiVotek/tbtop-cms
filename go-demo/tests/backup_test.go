package tests

import (
	"strings"
	"testing"

	"demo/bootstrap"
	"github.com/DiVotek/tbtop-cms/go/cms"
	backup "github.com/spatie/laravel-backup-go"
	laravel "go.laravel.com"
	"go.laravel.com/db"
)

// A backup that fails rings the staff as backup.failed (mail and bell by
// default): spatie's own notifier would mail BACKUP_MAIL_TO, which no cms
// host sets.
func TestAFailedBackupRingsTheStaff(t *testing.T) {
	client := newClientOn(t, "storage/testing.sqlite", func(c *cms.Config) {
		// No database either (the test's own sits in its transaction): an
		// empty backup fails.
		c.Backup = &cms.BackupConfig{DatabaseOnly: true, Configure: func(b *backup.Config) { b.Databases = []string{} }}
	})
	admin := adminUser(t, client, "admin@example.com")
	client.Command("backup:run").AssertFailed()

	if n, _ := db.Table("notifications").Count(client.Context()); n != 1 {
		t.Fatalf("%d notifications, want the admin's bell", n)
	}
	data := column(t, client, "notifications", "data", "notifiable_id", admin.ID).(map[string]any)
	if data["title"] != "Backup failed" || !strings.Contains(data["body"].(string), "no files to back up") {
		t.Errorf("the bell entry = %v", data)
	}
}

// backup:clean runs half an hour before backup:run, backup:monitor two
// hours after it.
func TestBackupsAreOnTheScheduler(t *testing.T) {
	client := newClientOn(t, "storage/testing.sqlite", func(c *cms.Config) {
		c.Backup = &cms.BackupConfig{At: "02:15"}
	})
	client.Command("schedule:list").AssertSuccessful().
		AssertOutputContains("tbtop-cms:backup:clean").AssertOutputContains("45 1 * * *").
		AssertOutputContains("tbtop-cms:backup:run").AssertOutputContains("15 2 * * *").
		AssertOutputContains("tbtop-cms:backup:monitor").AssertOutputContains("15 4 * * *")
}

// Backups on a public disk could be downloaded by anyone: the start refuses.
func TestABackupDiskMayNotBePublic(t *testing.T) {
	t.Setenv("APP_KEY", "base64:AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=")
	t.Setenv("DATABASE_URL", "sqlite::memory:")
	_, err := laravel.New(bootstrap.OptionsWith(func(c *cms.Config) {
		c.Backup = &cms.BackupConfig{Disks: []string{"public"}}
	}, nil))
	if err == nil || !strings.Contains(err.Error(), "backup disk [public] is public") {
		t.Errorf("err = %v", err)
	}
}

// cms:restore says what it would replace and changes nothing without --force.
func TestRestoreAsksForForce(t *testing.T) {
	client := newClientOn(t, "storage/testing.sqlite", func(c *cms.Config) {
		c.Backup = &cms.BackupConfig{Disks: []string{"local"}}
	})
	client.Command("cms:restore Laravel/2026-01-01-00-00-00.zip").AssertExitCode(1).
		AssertErrorOutputContains("Database: connection default (sqlite) is replaced").
		AssertErrorOutputContains("Nothing was changed. Run again with --force to restore.")
}

// Site health and cms:doctor read the backups as backup:monitor does: no
// archive yet (before the first backup:run) is a warning.
func TestDoctorChecksTheBackups(t *testing.T) {
	client := newClientOn(t, "storage/testing.sqlite", func(c *cms.Config) {
		c.Backup = &cms.BackupConfig{Configure: func(b *backup.Config) { b.Name = "doctor-check-" + t.Name() }}
	})
	client.Command("cms:doctor").AssertOutputContains(`[WARN] Backups: Backups are on, but no disk holds an archive yet.`)
}
