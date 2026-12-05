package tests

import (
	"context"
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	laravel "go.laravel.com"
	"go.laravel.com/db"
	"go.laravel.com/db/mysql"
	"go.laravel.com/laraveltest"
)

// testEnv is the test app's environment; kv are key, value pairs that
// replace or add keys. With CMS_TEST_DATABASE_URL set (a MySQL or Postgres
// database, see the README) the client runs there instead of on SQLite.
func testEnv(t testing.TB, kv ...string) laraveltest.Option {
	env := map[string]string{
		"APP_ENV": "testing", "DATABASE_URL": "sqlite:storage/testing.sqlite", "APP_URL": "http://localhost",
		"APP_DEBUG": "false", "CACHE_STORE": "memory", "SESSION_DRIVER": "memory",
	}
	for i := 0; i+1 < len(kv); i += 2 {
		env[kv[i]] = kv[i+1]
	}
	if other := os.Getenv("CMS_TEST_DATABASE_URL"); other != "" {
		env["DATABASE_URL"] = serverDB(t, other)
	}

	return laraveltest.Env(env)
}

// seedScenario loads a golden scenario's input (blog, landing…) into
// client's database and travels to the scenario's now.
func seedScenario(t *testing.T, client *laraveltest.Client, scenario string) {
	t.Helper()
	var input goldenInput
	readJSON(t, fixtures+"/"+scenario+"/input.json", &input)
	now, err := time.Parse(time.RFC3339, input.Now)
	if err != nil {
		t.Fatal(err)
	}
	client.TravelTo(now)
	seed(t, client, input)
}

// openDBs marks the server databases a client of the running test holds.
var openDBs []bool

// serverDB is the database base names for one client. On SQLite every client
// gets its own in-memory database; on a server, clients share a database and
// each runs in its own uncommitted transaction, so a second client open in
// the same test would wait on the first one's rows. It gets the database of
// the same name with _2 (_3…) added instead, free again once its test ends.
func serverDB(t testing.TB, base string) string {
	slot := slices.Index(openDBs, false)
	if slot < 0 {
		slot = len(openDBs)
		openDBs = append(openDBs, false)
	}
	openDBs[slot] = true
	t.Cleanup(func() { openDBs[slot] = false })
	if slot == 0 {
		return base
	}
	suffix := fmt.Sprintf("_%d", slot+1)
	if i := strings.Index(base, "?"); i >= 0 {
		return base[:i] + suffix + base[i:]
	}

	return base + suffix
}

// newTestClient is laraveltest.New with the auto-increment counters of a
// server database back at the rows it holds, as on SQLite's fresh database:
// a rolled-back test leaves them where its inserts took them, and the tests
// name the ids they create.
func newTestClient(t testing.TB, options laravel.Options, with ...laraveltest.Option) *laraveltest.Client {
	t.Helper()
	url := os.Getenv("CMS_TEST_DATABASE_URL")
	mySQL := strings.HasPrefix(url, "mysql") || strings.HasPrefix(url, "mariadb")
	var name string
	if mySQL {
		// Registered first, this runs after the client's rollback.
		t.Cleanup(func() {
			if committedByDDL[t] {
				delete(committedByDDL, t)
				emptyTables(t, url, name)
			}
		})
	}
	client := laraveltest.New(t, options, with...)
	switch {
	case strings.HasPrefix(url, "postgres"):
		syncSequences(t, client)
	case mySQL:
		var err error
		if name, err = db.SelectOne[string](client.Context(), "select database()"); err != nil {
			t.Fatal(err)
		}
		resetAutoIncrements(t, url, name)
	}

	return client
}

// committedByDDL marks the tests whose DDL committed their MySQL
// transaction (see ddlCommits).
var committedByDDL = map[testing.TB]bool{}

// ddlCommits is for a test that changes the schema: on MySQL a DDL statement
// commits the test's transaction, so the rows it holds then stay in the test
// database; the test's end deletes them.
func ddlCommits(t testing.TB) { committedByDDL[t] = true }

// sideDB is a connection of its own to the MySQL database name, beside the
// client's transaction.
func sideDB(t testing.TB, url, name string) *db.DB {
	t.Helper()
	base, query, _ := strings.Cut(url, "?")
	side, err := db.Open(db.Config{URL: base[:strings.LastIndex(base, "/")+1] + name + "?" + query, MaxConnections: 1}, mysql.Driver)
	if err != nil {
		t.Fatal(err)
	}

	return side
}

// emptyTables deletes the rows of every table of the MySQL database name but
// the migrator's and laraveltest's own.
func emptyTables(t testing.TB, url, name string) {
	side := sideDB(t, url, name)
	defer side.Close()
	bg := context.Background()
	tables, err := side.Select[string](bg, `select table_name from information_schema.tables
		where table_schema = database() and table_name not in ('migrations', 'laraveltest_build')`)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := side.Exec(bg, "set foreign_key_checks = 0"); err != nil {
		t.Fatal(err)
	}
	for _, table := range tables {
		if _, err := side.Exec(bg, "truncate table `"+table+"`"); err != nil {
			t.Fatalf("empty %s: %v", table, err)
		}
	}
}

// syncSequences sets each Postgres sequence to follow its column's highest
// value, the client's uncommitted rows included: rows inserted with their
// ids (a golden seed) leave the sequence behind them.
func syncSequences(t testing.TB, client *laraveltest.Client) {
	t.Helper()
	if !strings.HasPrefix(os.Getenv("CMS_TEST_DATABASE_URL"), "postgres") {
		return
	}
	_, err := db.Exec(client.Context(), `DO $$
DECLARE r record;
BEGIN
	FOR r IN SELECT table_name, column_name, pg_get_serial_sequence(quote_ident(table_name), column_name) AS seq
		FROM information_schema.columns
		WHERE table_schema = current_schema() AND (column_default LIKE 'nextval(%' OR is_identity = 'YES')
	LOOP
		EXECUTE format('SELECT setval(%L, coalesce((SELECT max(%I) FROM %I), 0) + 1, false)', r.seq, r.column_name, r.table_name);
	END LOOP;
END $$`)
	if err != nil {
		t.Fatalf("sync sequences: %v", err)
	}
}

// resetAutoIncrements lowers each MySQL table's AUTO_INCREMENT to follow its
// rows. ALTER TABLE commits, so it runs on a connection of its own, before
// the client's transaction has touched the table.
func resetAutoIncrements(t testing.TB, url, name string) {
	t.Helper()
	side := sideDB(t, url, name)
	defer side.Close()
	bg := context.Background()
	// information_schema caches AUTO_INCREMENT for a day by default.
	if _, err := side.Exec(bg, "set session information_schema_stats_expiry = 0"); err != nil {
		t.Fatal(err)
	}
	tables, err := side.Select[string](bg, `select table_name from information_schema.tables
		where table_schema = database() and auto_increment > 1`)
	if err != nil {
		t.Fatal(err)
	}
	for _, table := range tables {
		if _, err := side.Exec(bg, "alter table `"+table+"` auto_increment = 1"); err != nil {
			t.Fatalf("reset %s: %v", table, err)
		}
	}
}
