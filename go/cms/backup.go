package cms

import (
	"context"
	"fmt"
	"html"
	"maps"
	"net/url"
	"path/filepath"
	"slices"
	"strings"
	"time"

	dbdumper "github.com/spatie/db-dumper-go"
	backup "github.com/spatie/laravel-backup-go"
	laravel "go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/db"
	"go.laravel.com/mail"
	"go.laravel.com/notification"
	"go.laravel.com/schedule"

	"github.com/DiVotek/tbtop-cms/go/cms/lang"
)

/* Backups are spatie/laravel-backup-go, which the cms registers when
Config.Backup is set, with the site's defaults: the database and the files of
the local media disks in one zip, on the backup disks. The scheduler runs
backup:clean, backup:run and backup:monitor daily, and a failed backup,
cleanup or health check reaches the staff as backup.failed (Settings →
Notifications picks its channels). spatie has no restore: cms:restore puts an
archive back (see backup_restore.go).

A SQLite database is copied with SQLite's online backup through the app's own
driver, so the server needs no sqlite3 binary; PostgreSQL and MySQL are dumped
by pg_dump and mysqldump (or mariadb-dump), which must be on the server's PATH,
and cms:restore loads them with psql and mysql. */

// BackupFailed is the backup.failed notification's key.
const BackupFailed = "backup.failed"

// BackupConfig turns on backups (Config.Backup):
//
//	cms.Config{Backup: &cms.BackupConfig{Disks: []string{"s3"}}}
//
// backup:run, backup:clean, backup:monitor and backup:list are spatie's
// commands; cms:restore is the cms's. BACKUP_ARCHIVE_PASSWORD encrypts the
// zip (AES-256), as spatie reads it.
type BackupConfig struct {
	// Disks are the laravel-go disks the archives go to: ["local"]
	// (storage/app/private) by default. An off-site disk (S3, R2) is what
	// survives the server. A public local disk is a start error: anyone
	// could download the site's database.
	Disks []string
	// At is when backup:run runs each day, in the app's timezone ("01:30").
	// backup:clean runs half an hour before it and backup:monitor two hours
	// after.
	At string
	// DatabaseOnly leaves the media files out of the archive.
	DatabaseOnly bool
	// Configure changes spatie's config after the cms's defaults: its
	// retention (7 days of every backup, then dailies for 16 days, weeklies
	// for 8 weeks, monthlies for 4 months, yearlies for 2 years, 5 GB at
	// most), more files, the archive name. Notifications stay the cms's
	// unless it sets Notifications.Deliver.
	Configure func(*backup.Config)
}

// runAt is the daily time of backup:run; clean and monitor hang off it.
func (b *BackupConfig) runAt() (run, clean, monitor string, err error) {
	at := b.At
	if at == "" {
		at = "01:30"
	}
	t, err := time.Parse("15:04", at)
	if err != nil {
		return "", "", "", fmt.Errorf("Backup.At [%s] is not HH:MM", b.At)
	}

	return t.Format("15:04"), t.Add(-30 * time.Minute).Format("15:04"), t.Add(2 * time.Hour).Format("15:04"), nil
}

// registerBackup registers spatie's package with the cms's defaults and
// puts its commands on the scheduler.
func (c *CMS) registerBackup(app *laravel.Registrar) error {
	b := c.cfg.Backup
	if _, _, _, err := b.runAt(); err != nil {
		return err
	}
	appCfg := app.Config()
	disks := b.Disks
	if len(disks) == 0 {
		disks = []string{"local"}
	}
	for _, name := range disks {
		if local, ok := appCfg.Filesystems.Disks[name].(config.LocalDisk); ok && local.Public {
			return fmt.Errorf("tbtop-cms: backup disk [%s] is public: anyone could download the backups", name)
		}
	}
	defaults := func(cfg *backup.Config) {
		cfg.Disks = slices.Clone(disks)
		cfg.Files = backup.FileSelection{Include: []string{}, Exclude: []string{}, RelativePath: appCfg.App.BasePath}
		if !b.DatabaseOnly {
			cfg.Files.Include = c.mediaRoots(appCfg)
		}
		cfg.ResolveDatabase = resolveBackupDatabase
		cfg.Notifications.Deliver = deliverBackupNotice
	}
	configure := []func(*backup.Config){defaults}
	if b.Configure != nil {
		configure = append(configure, b.Configure)
	}
	app.Commands(&restoreCommand{})

	return backup.New(configure...).Register(app)
}

// scheduleBackup puts spatie's commands on the scheduler.
func (c *CMS) scheduleBackup(s *schedule.Schedule) {
	run, clean, monitor, _ := c.cfg.Backup.runAt()
	s.Command("backup:clean").At(clean).WithoutOverlapping().OnOneRunner().Name("tbtop-cms:backup:clean")
	s.Command("backup:run").At(run).WithoutOverlapping().OnOneRunner().Name("tbtop-cms:backup:run")
	s.Command("backup:monitor").At(monitor).OnOneRunner().Name("tbtop-cms:backup:monitor")
}

// mediaRoots are the absolute roots of the media disks that are local
// folders; a remote disk (S3, R2) keeps its own copies and is skipped.
func (c *CMS) mediaRoots(appCfg *config.Config) []string {
	roots := []string{} // nil would make spatie take the whole app folder
	for _, name := range slices.Sorted(maps.Keys(c.cfg.MediaDisks)) {
		local, ok := appCfg.Filesystems.Disks[name].(config.LocalDisk)
		if !ok {
			continue
		}
		root := local.Root
		if !filepath.IsAbs(root) {
			root = filepath.Join(appCfg.App.BasePath, root)
		}
		if !slices.Contains(roots, root) {
			roots = append(roots, root)
		}
	}

	return roots
}

// backupConnection is the URL of connection name ("default" is the app's
// default database).
func backupConnection(ctx context.Context, name string) (string, error) {
	cfg := config.From(ctx).Database
	conn, ok := cfg.Connections[name]
	if name == "default" || (!ok && name == cfg.Default) {
		conn, ok = cfg.Connection, cfg.Default == ""
		if !ok {
			conn, ok = cfg.Connections[cfg.Default]
		}
	}
	if !ok {
		return "", fmt.Errorf("backup: unknown database connection %q", name)
	}
	if conn.WriteURL != "" {
		return conn.WriteURL, nil
	}

	return conn.URL, nil
}

// backupScheme is the driver a database URL names: sqlite, postgres or mysql.
func backupScheme(raw string) string {
	scheme, _, _ := strings.Cut(raw, ":")
	switch strings.ToLower(scheme) {
	case "sqlite", "sqlite3":
		return "sqlite"
	case "postgres", "postgresql", "pgsql":
		return "postgres"
	case "mysql", "mariadb":
		return strings.ToLower(scheme)
	}

	return ""
}

// connectionContext is ctx on connection name.
func connectionContext(ctx context.Context, name string) context.Context {
	if name == "default" {
		return ctx
	}

	return db.Connection(ctx, name)
}

// resolveBackupDatabase is spatie's ResolveDatabase: SQLite through the
// online backup of the app's driver, PostgreSQL and MySQL through their dump
// tools. A PostgreSQL dump drops what it creates first (--clean), so
// cms:restore loads it over a live schema.
func resolveBackupDatabase(ctx context.Context, name string) (backup.Database, error) {
	raw, err := backupConnection(ctx, name)
	if err != nil {
		return backup.Database{}, err
	}
	var dumper *dbdumper.Dumper
	switch backupScheme(raw) {
	case "sqlite":
		return backup.Database{Connection: name, Filename: "sqlite-" + name + "-database.sqlite", Dump: func(ctx context.Context, file string) error {
			return sqliteCopy(connectionContext(ctx, name), file, false)
		}}, nil
	case "postgres":
		dumper = dbdumper.New(dbdumper.PostgreSQL)
		dumper.ExtraOptions = []string{"--clean", "--if-exists", "--no-owner", "--no-privileges"}
	case "mysql":
		dumper = dbdumper.New(dbdumper.MySQL)
		dumper.SingleTransaction, dumper.SkipLockTables = true, true
	case "mariadb":
		dumper = dbdumper.New(dbdumper.MariaDB)
		dumper.SingleTransaction, dumper.SkipLockTables = true, true
	default:
		return backup.Database{}, fmt.Errorf("backup: connection %q is no SQLite, PostgreSQL or MySQL database", name)
	}
	if err := dumper.SetDatabaseURL(raw); err != nil {
		return backup.Database{}, fmt.Errorf("backup: connection %q: %w", name, err)
	}
	if u, err := url.Parse(raw); err == nil {
		dumper.Socket = u.Query().Get("unix_socket")
	}

	return backup.Database{Connection: name, Filename: string(dumper.Database) + "-" + dumper.DBName + ".sql", Dump: dumper.DumpToFile}, nil
}

// BackupFailedType is backup.failed: a backup, a cleanup or a health check
// that failed. Staff only, mail and bell by default.
type BackupFailedType struct{}

// Key implements [NotificationType].
func (BackupFailedType) Key() string { return BackupFailed }

// Label implements [NotificationType].
func (BackupFailedType) Label(ctx context.Context, locale string) string {
	return lang.T(ctx, locale, "backup.port.label")
}

// DefaultChannels implements [DefaultChannels].
func (BackupFailedType) DefaultChannels() []string { return []string{"mail", "bell"} }

// Ability implements [NotificationAbility]: Site health's, where a failed
// backup shows too.
func (BackupFailedType) Ability() string { return AbilitySettings }

// BackupFailedNotification is backup.failed as laravel-go sends it.
type BackupFailedNotification struct {
	// Event is spatie's event: BackupHasFailed, CleanupHasFailed or
	// UnhealthyBackupWasFound.
	Event string
	// Backup is the backup's name, Disk the disk it failed on ("" when the
	// run failed before a disk).
	Backup, Disk string
	// Problems are the error, or each failed health check.
	Problems []string
	Channels []string
}

// Messages are a plain mail and the short form, in to's locale.
func (n BackupFailedNotification) Messages(ctx context.Context, to Recipient) (notification.Messages, error) {
	title := lang.T(ctx, to.Locale, backupTitles[n.Event])
	lines := []string{n.Backup}
	if n.Disk != "" {
		lines[0] += " · " + n.Disk
	}
	lines = append(lines, n.Problems...)
	body := "<b>" + html.EscapeString(title) + "</b>"
	for _, l := range lines {
		body += "\n" + html.EscapeString(l)
	}

	return Messages(n.Channels,
		mail.Message{Subject: title + ": " + n.Backup, Text: strings.Join(lines, "\n\n")},
		Short{Title: title, Body: body}), nil
}

// backupTitles are the lang keys of the events backup.failed reports.
var backupTitles = map[string]string{
	"BackupHasFailed":         "backup.port.backup_failed",
	"CleanupHasFailed":        "backup.port.cleanup_failed",
	"UnhealthyBackupWasFound": "backup.port.unhealthy",
}

// deliverBackupNotice is spatie's Notifications.Deliver: the failures go to
// the staff as backup.failed, the rest only to the log (spatie logs them).
func deliverBackupNotice(ctx context.Context, notice backup.Notice) error {
	if _, failed := backupTitles[notice.Event]; !failed {
		return nil
	}
	site := From(ctx)
	n := BackupFailedNotification{Event: notice.Event, Backup: notice.BackupName, Disk: notice.DiskName}
	if len(notice.Failures) == 0 {
		n.Problems = []string{notice.Message}
	}
	for _, f := range notice.Failures {
		n.Problems = append(n.Problems, f.Message)
	}
	channels, err := site.EnabledChannels(ctx, BackupFailed)
	if err != nil {
		return err
	}
	n.Channels = channels
	staff, err := site.StaffRecipients(ctx)
	if err != nil {
		return err
	}
	if err := site.Notify(ctx, BackupFailed, n, staff...); err != nil {
		report(ctx, err, "notifying staff of a failed backup")
	}

	return nil
}

// checkBackups is spatie's backup:monitor read without notifying: every
// backup disk reachable and passing its checks (by default a backup newer
// than a day and under 5 GB in all). A backup that silently stopped shows on
// Site health and in cms:doctor, not only in a mail that may not arrive.
func (c *CMS) checkBackups(ctx context.Context, locale string) (HealthResult, error) {
	const id = "backups"
	if c.cfg.Backup == nil {
		return result(ctx, locale, id, HealthOK, "off", ""), nil
	}
	statuses, err := backup.From(ctx).Statuses(ctx, "")
	if err != nil {
		return HealthResult{}, err
	}
	// No archive anywhere is a site whose first backup:run is still ahead
	// (a fresh install): a warning. A disk that fails otherwise is an error.
	var newest time.Time
	for _, s := range statuses {
		for _, b := range s.Backups {
			if b.Date.After(newest) {
				newest = b.Date
			}
		}
	}
	for _, s := range statuses {
		if len(s.Failures) > 0 && (!s.Reachable || len(s.Backups) > 0 || !newest.IsZero()) {
			return result(ctx, locale, id, HealthError, "failing", "hints.failing", "disk", s.Disk, "error", s.Failures[0].Message), nil
		}
	}
	if newest.IsZero() {
		return result(ctx, locale, id, HealthWarning, "none", "hints.none"), nil
	}

	return result(ctx, locale, id, HealthOK, "ok", "", "at", newest.UTC().Format("2006-01-02 15:04 UTC")), nil
}
