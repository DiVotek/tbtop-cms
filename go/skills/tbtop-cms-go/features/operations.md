<!-- Written by TestFeatures from go/internal/features and the code; do not edit. -->

# Running the site

`go doc github.com/DiVotek/tbtop-cms/go/cms <name>` has the details of a `Config` field's type, an interface or a function.

## Backups

The database and the media files copied every day, and a command that loads them back.

**Off** until the host sets `Config.Backup`.

Send the archives to a disk off the server (`Disks: []string{"s3"}`): the default is local. PostgreSQL
and MySQL need their dump and client binaries on the server, SQLite needs nothing. The scheduler must run.
A failed backup is reported to the staff. `cms:restore` only
says what it would replace; `--force` loads the backup.

- `Config.Backup`: Backup turns on daily backups of the database and the media files (spatie/laravel-backup-go) and cms:restore; nil leaves them off
- `Config.Backup.At`: At is when backup:run runs each day, in the app's timezone ("01:30")
- `Config.Backup.Configure`: Configure changes spatie's config after the cms's defaults
- `Config.Backup.DatabaseOnly`: DatabaseOnly leaves the media files out of the archive
- `Config.Backup.Disks`: Disks are the laravel-go disks the archives go to
- `cms:restore`: Restore the database and the media files from a backup archive

## Site health

Finds what is set up wrong: scheduler, mail, media disk, backups, system pages.

- `CMS.Health()`: Health runs every check, in locale
- `cms:doctor`: Run the CMS health checks and report anything that needs attention
- `cms.site-health` admin page: Site health (System → Site health)

## Content cache

The site's content reads are kept between requests and dropped on every write.

**On by default**; the host's `Config.Cache.Off` turns it off.

- `Config.Cache.Off`: Off reads the database on every request
- `Config.Cache.Store`: Store names the cache store; "" takes the application's default
- `Config.Cache.TTL`: TTL is how long a cached read lives before it is computed again (an hour)

## Security headers

Headers every site response carries; replace or drop any of them.

- `Config.SecurityHeaders`: SecurityHeaders are set on every site response; nil takes DefaultSecurityHeaders, and a header with an empty value is left off

## Debug

Block errors shown on the page in development.

- `Config.Debug`: Debug is cms.debug (block errors shown on the page); nil takes APP_DEBUG
