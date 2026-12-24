## Backups

Send the archives to a disk off the server (`Disks: []string{"s3"}`): the default is local. PostgreSQL
and MySQL need their dump and client binaries on the server, SQLite needs nothing. The scheduler must run.
A failed backup is reported to the staff. `cms:restore` only
says what it would replace; `--force` loads the backup.
