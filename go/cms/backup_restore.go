package cms

import (
	"context"
	"database/sql/driver"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"strconv"
	"strings"

	dbdumper "github.com/spatie/db-dumper-go"
	backup "github.com/spatie/laravel-backup-go"
	"github.com/yeka/zip"
	laravel "go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/console"
	"go.laravel.com/db"
	"go.laravel.com/storage"
	"modernc.org/sqlite"
)

/* cms:restore puts a backup:run archive back: its database dump over the
connection's database, and its media files over the media disks' folders.
Files uploaded after the backup stay where they are, and tables created after
it stay too. It runs on the server with the site stopped: requests that write
during a restore are lost. */

// restoreCommand is cms:restore.
type restoreCommand struct {
	disk, connection, password string
	force, onlyDB, onlyFiles   bool
}

func (*restoreCommand) Name() string { return "cms:restore" }
func (*restoreCommand) Description() string {
	return "Restore the database and the media files from a backup archive"
}

func (*restoreCommand) Arguments() []laravel.Argument {
	return []laravel.Argument{{Name: "archive", Description: "The archive's path on the backup disk (default: the newest)"}}
}

func (cmd *restoreCommand) Flags(flags *flag.FlagSet) {
	flags.StringVar(&cmd.disk, "disk", "", "The backup `disk` to read (default: the first)")
	flags.StringVar(&cmd.connection, "connection", "default", "The database `connection` to restore into")
	flags.StringVar(&cmd.password, "password", "", "The archive's `password` (default: BACKUP_ARCHIVE_PASSWORD)")
	flags.BoolVar(&cmd.force, "force", false, "Restore: without it the command only says what it would replace")
	flags.BoolVar(&cmd.onlyDB, "only-db", false, "Restore only the database")
	flags.BoolVar(&cmd.onlyFiles, "only-files", false, "Restore only the media files")
}

func (cmd *restoreCommand) Run(ctx context.Context, out *console.Console) error {
	if cmd.onlyDB && cmd.onlyFiles {
		return errors.New("--only-db and --only-files cannot be combined")
	}
	diskName, archive, err := cmd.pick(ctx, out.Args)
	if err != nil {
		return err
	}
	appCfg := config.From(ctx)
	roots := From(ctx).mediaRoots(appCfg)
	target, err := backupConnection(ctx, cmd.connection)
	if err != nil {
		return err
	}
	out.Infof("Archive: %s on disk %s", archive, diskName)
	if !cmd.onlyFiles {
		out.Infof("Database: connection %s (%s) is replaced", cmd.connection, backupScheme(target))
	}
	if !cmd.onlyDB {
		out.Infof("Files: %s are overwritten from the archive", strings.Join(relativeTo(appCfg.App.BasePath, roots), ", "))
	}
	if !cmd.force {
		out.Warn("Nothing was changed. Run again with --force to restore.")

		return console.Exit(1)
	}
	local, cleanup, err := downloadArchive(ctx, diskName, archive)
	if err != nil {
		return err
	}
	defer cleanup()
	r, err := zip.OpenReader(local)
	if err != nil {
		return fmt.Errorf("open %s: %w", archive, err)
	}
	defer r.Close()
	password := cmd.password
	if password == "" {
		password = os.Getenv("BACKUP_ARCHIVE_PASSWORD")
	}
	if !cmd.onlyFiles {
		if err := restoreDatabase(ctx, r.File, password, cmd.connection, target, filepath.Dir(local)); err != nil {
			return err
		}
		out.Success("Database restored.")
	}
	if !cmd.onlyDB {
		n, err := restoreFiles(r.File, password, appCfg.App.BasePath, roots)
		if err != nil {
			return err
		}
		out.Successf("%d media files restored.", n)
	}
	// A cache outside the database still holds the content of before.
	From(ctx).store.content.bump(ctx)
	if !cmd.onlyFiles {
		out.Info("Next: run migrate, as the backup may be older than the code, then start the site.")
	}

	return nil
}

// pick is the backup disk and the archive's path: the argument, else the
// newest archive spatie lists on the disk.
func (cmd *restoreCommand) pick(ctx context.Context, args []string) (string, string, error) {
	statuses, err := backup.From(ctx).Statuses(ctx, "")
	if err != nil {
		return "", "", err
	}
	for _, s := range statuses {
		if cmd.disk != "" && s.Disk != cmd.disk {
			continue
		}
		if len(args) > 0 && args[0] != "" {
			return s.Disk, args[0], nil
		}
		if !s.Reachable || len(s.Backups) == 0 {
			return "", "", fmt.Errorf("no backups on disk %s", s.Disk)
		}

		return s.Disk, s.Backups[0].Path, nil
	}

	return "", "", fmt.Errorf("%q is no backup disk", cmd.disk)
}

func relativeTo(base string, paths []string) []string {
	out := make([]string, len(paths))
	for i, p := range paths {
		if rel, err := filepath.Rel(base, p); err == nil {
			p = rel
		}
		out[i] = p
	}

	return out
}

// downloadArchive copies the archive into a temporary folder.
func downloadArchive(ctx context.Context, diskName, archive string) (string, func(), error) {
	dir, err := os.MkdirTemp("", "cms-restore-")
	if err != nil {
		return "", nil, err
	}
	cleanup := func() { _ = os.RemoveAll(dir) }
	in, err := storage.From(ctx).Disk(diskName).ReadStream(ctx, archive)
	if err != nil {
		cleanup()

		return "", nil, fmt.Errorf("read %s: %w", archive, err)
	}
	defer in.Close()
	local := filepath.Join(dir, path.Base(archive))
	if err := writeFile(local, in); err != nil {
		cleanup()

		return "", nil, err
	}

	return local, cleanup, nil
}

// replaceFile writes name whole or not at all, readable by a web server that
// runs as another user, as an upload is.
func replaceFile(name string, in io.Reader) error {
	f, err := os.CreateTemp(filepath.Dir(name), ".cms-restore-*")
	if err != nil {
		return err
	}
	_, err = io.Copy(f, in)
	err = errors.Join(err, f.Chmod(0o644), f.Close())
	if err == nil {
		err = os.Rename(f.Name(), name)
	}
	if err != nil {
		_ = os.Remove(f.Name())
	}

	return err
}

// writeFile writes a file only this user reads.
func writeFile(name string, in io.Reader) error {
	f, err := os.OpenFile(name, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	if _, err := io.Copy(f, in); err != nil {
		_ = f.Close()

		return err
	}

	return f.Close()
}

// openEntry opens an archive entry, decrypting it with password.
func openEntry(f *zip.File, password string) (io.ReadCloser, error) {
	if f.IsEncrypted() {
		if password == "" {
			return nil, errors.New("the archive is encrypted: pass --password or set BACKUP_ARCHIVE_PASSWORD")
		}
		f.SetPassword(password)
	}

	return f.Open()
}

// restoreDatabase loads the archive's one database dump into connection.
func restoreDatabase(ctx context.Context, files []*zip.File, password, connection, target, tmp string) error {
	var dumps []*zip.File
	for _, f := range files {
		if strings.HasPrefix(f.Name, "db-dumps/") && !strings.HasSuffix(f.Name, "/") {
			dumps = append(dumps, f)
		}
	}
	if len(dumps) != 1 {
		return fmt.Errorf("the archive holds %d database dumps, cms:restore loads exactly one", len(dumps))
	}
	dump := dumps[0]
	driverName, _, _ := strings.Cut(path.Base(dump.Name), "-")
	want := backupScheme(target)
	if driverName == "postgresql" {
		driverName = "postgres"
	}
	if driverName != want {
		return fmt.Errorf("the dump %s is no %s dump", dump.Name, want)
	}
	in, err := openEntry(dump, password)
	if err != nil {
		return err
	}
	defer in.Close()
	file := filepath.Join(tmp, path.Base(dump.Name))
	if err := writeFile(file, in); err != nil {
		return err
	}
	switch want {
	case "sqlite":
		return sqliteCopy(connectionContext(ctx, connection), file, true)
	case "postgres":
		return loadDump(ctx, dbdumper.PostgreSQL, target, file, tmp)
	default:
		return loadDump(ctx, dbdumper.MySQL, target, file, tmp)
	}
}

// loadDump feeds a dump to psql or mysql, credentials in a file of their own.
func loadDump(ctx context.Context, kind dbdumper.Database, target, file, tmp string) error {
	d := dbdumper.New(kind)
	if err := d.SetDatabaseURL(target); err != nil {
		return err
	}
	var cmd *exec.Cmd
	credentials := filepath.Join(tmp, "credentials")
	if kind == dbdumper.PostgreSQL {
		escape := strings.NewReplacer(`\`, `\\`, ":", `\:`)
		line := strings.Join([]string{escape.Replace(d.Host), strconv.Itoa(d.Port), escape.Replace(d.DBName), escape.Replace(d.UserName), escape.Replace(d.Password)}, ":")
		if err := os.WriteFile(credentials, []byte(line+"\n"), 0o600); err != nil {
			return err
		}
		cmd = exec.CommandContext(ctx, "psql", "-X", "-q", "-w", "-v", "ON_ERROR_STOP=1", "-h", d.Host, "-p", strconv.Itoa(d.Port), "-U", d.UserName, "-d", d.DBName,
			// A dump that fails half way leaves the database as it was.
			"--single-transaction", "-f", file)
		cmd.Env = append(os.Environ(), "PGPASSFILE="+credentials)
	} else {
		quote := func(s string) string { return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(s) + `"` }
		ini := "[client]\nuser = " + quote(d.UserName) + "\npassword = " + quote(d.Password) + "\nhost = " + quote(d.Host) + "\nport = " + strconv.Itoa(d.Port) + "\n"
		if err := os.WriteFile(credentials, []byte(ini), 0o600); err != nil {
			return err
		}
		in, err := os.Open(file)
		if err != nil {
			return err
		}
		defer in.Close()
		cmd = exec.CommandContext(ctx, "mysql", "--defaults-extra-file="+credentials, d.DBName)
		cmd.Stdin = in
	}
	var stderr strings.Builder
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("%s: %w: %s", cmd.Path, err, strings.TrimSpace(stderr.String()))
	}

	return nil
}

// restoreFiles writes the archive's files that lie in the media roots back
// in place; every other entry (the dump, files of folders no longer a media
// disk) is skipped.
func restoreFiles(files []*zip.File, password, base string, roots []string) (int, error) {
	n := 0
	for _, f := range files {
		if strings.HasPrefix(f.Name, "db-dumps/") || strings.HasSuffix(f.Name, "/") {
			continue
		}
		dest := filepath.Join(base, filepath.FromSlash(f.Name))
		if !insideAny(dest, roots) {
			continue
		}
		if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
			return n, err
		}
		in, err := openEntry(f, password)
		if err != nil {
			return n, err
		}
		err = replaceFile(dest, in)
		_ = in.Close()
		if err != nil {
			return n, err
		}
		n++
	}

	return n, nil
}

func insideAny(name string, roots []string) bool {
	for _, root := range roots {
		rel, err := filepath.Rel(root, name)
		if err == nil && rel != "." && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			return true
		}
	}

	return false
}

// sqliteCopy copies the SQLite database of ctx's connection to file, or
// with restore file over it, with SQLite's online backup.
func sqliteCopy(ctx context.Context, file string, restore bool) error {
	if db.InTransaction(ctx) {
		// The copy takes a connection of its own: it would wait on this one.
		return errors.New("a SQLite backup or restore cannot run inside a transaction")
	}
	conn, err := db.From(ctx).Writer().Pool().Conn(ctx)
	if err != nil {
		return err
	}
	defer conn.Close()

	return conn.Raw(func(raw any) error {
		c, ok := raw.(interface {
			driver.Conn
			NewBackup(string) (*sqlite.Backup, error)
			NewRestore(string) (*sqlite.Backup, error)
		})
		if !ok {
			return fmt.Errorf("the connection's driver %T has no SQLite backup", raw)
		}
		var b *sqlite.Backup
		if restore {
			b, err = c.NewRestore(file)
		} else {
			b, err = c.NewBackup(file)
		}
		if err != nil {
			return err
		}
		if _, err := b.Step(-1); err != nil {
			_ = b.Finish()

			return err
		}

		return b.Finish()
	})
}
