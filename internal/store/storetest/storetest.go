// Package storetest has the tests run on any of the databases. They are written for an SQLite file
// in a folder of their own; with DCIMSUM_TEST_DATABASE_URL set to the address of a server, each file
// is a new database there instead. scripts/dbtest.sh starts a server and sets it.
package storetest

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"log/slog"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/go-sql-driver/mysql"
	_ "github.com/jackc/pgx/v5/stdlib" // registers the "pgx" driver

	"github.com/kanggu12/dcimsum/internal/store/dialect"
)

// Env names the server. Its user may make and drop databases, so it is one that is there for the
// tests alone.
const Env = "DCIMSUM_TEST_DATABASE_URL"

// Server is whether the tests run on a server, for those about the file itself.
func Server() bool { return os.Getenv(Env) != "" }

// OnlySQLite leaves a test out on a server: it is about the file that SQLite keeps.
func OnlySQLite(tb testing.TB) {
	tb.Helper()
	if Server() {
		tb.Skip("about SQLite's file")
	}
}

var (
	mu sync.Mutex
	// made are the databases there are, by the file each stands for.
	made = map[string]string{}
)

// URL is the address for a server under test whose database a test would have at path, and empty
// when that is where it is.
func URL(tb testing.TB, path string) string {
	if !Server() {
		return ""
	}
	return Where(tb, path)
}

// Where is where to open the store that a test has at path: the path, or the address of the
// database that stands for it. Asked again with the same path, it is the same one.
func Where(tb testing.TB, path string) string {
	tb.Helper()
	server := os.Getenv(Env)
	if server == "" {
		return path
	}
	mu.Lock()
	defer mu.Unlock()
	if at, ok := made[path]; ok {
		return at
	}
	u, err := url.Parse(server)
	if err != nil {
		tb.Fatal(err)
	}
	// Test binaries run at once, each with folders of other names.
	sum := sha256.Sum256([]byte(path))
	name := "t_" + hex.EncodeToString(sum[:10])
	create, drop := "CREATE DATABASE "+name, "DROP DATABASE "+name
	if strings.HasPrefix(u.Scheme, "postgres") {
		drop += " WITH (FORCE)"
	}
	run(tb, u, create)
	tb.Cleanup(func() {
		mu.Lock()
		defer mu.Unlock()
		delete(made, path)
		run(tb, u, drop)
	})
	at := *u
	at.Path = "/" + name
	made[path] = at.String()
	return made[path]
}

// Numbers is the end of a SELECT that gives a row for each number n from 1 up to so many, at most
// 100,000, in their order: "INSERT INTO jobs (created_at) SELECT n" + Numbers(1000).
func Numbers(upTo int) string {
	const digit = "(SELECT 0 AS d UNION ALL SELECT 1 UNION ALL SELECT 2 UNION ALL SELECT 3 UNION ALL SELECT 4 UNION ALL " +
		"SELECT 5 UNION ALL SELECT 6 UNION ALL SELECT 7 UNION ALL SELECT 8 UNION ALL SELECT 9) "
	return " FROM (SELECT 1 + d1.d + 10 * d2.d + 100 * d3.d + 1000 * d4.d + 10000 * d5.d AS n FROM " + digit + "d1 CROSS JOIN " + digit +
		"d2 CROSS JOIN " + digit + "d3 CROSS JOIN " + digit + "d4 CROSS JOIN " + digit + "d5) i WHERE n <= " + strconv.Itoa(upTo) + " ORDER BY n"
}

// Refuse are the statements that make the database refuse to change a table, as one does that has no
// room: op is INSERT or UPDATE, and when says of which rows, as in "NEW.state = 'done'". The trigger
// has the name given. kind is the store's, which this package cannot import.
func Refuse(kind, name, op, table, when string) []string {
	switch kind {
	case "sqlite":
		return []string{"CREATE TRIGGER " + name + " BEFORE " + op + " ON " + table + " WHEN " + when + " BEGIN SELECT RAISE(ABORT, 'no room'); END"}
	case "postgres":
		return []string{
			dialect.Own + "CREATE FUNCTION " + name + "() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'no room'; END $$",
			dialect.Own + "CREATE TRIGGER " + name + " BEFORE " + op + " ON " + table + " FOR EACH ROW WHEN (" + when + ") EXECUTE FUNCTION " + name + "()",
		}
	}
	return []string{dialect.Own + "CREATE TRIGGER " + name + " BEFORE " + op + " ON " + table + " FOR EACH ROW BEGIN IF " + when +
		" THEN SIGNAL SQLSTATE '45000' SET MESSAGE_TEXT = 'no room'; END IF; END"}
}

// Allow is the statement that takes such a trigger away again.
func Allow(kind, name, table string) string {
	if kind == "postgres" {
		return dialect.Own + "DROP TRIGGER " + name + " ON " + table
	}
	return "DROP TRIGGER " + name
}

// run runs a statement on the server.
func run(tb testing.TB, u *url.URL, statement string) {
	tb.Helper()
	db, err := sql.Open("pgx", u.String())
	if !strings.HasPrefix(u.Scheme, "postgres") {
		cfg := mysql.NewConfig()
		cfg.User, cfg.Net, cfg.Addr = u.User.Username(), "tcp", u.Host
		cfg.Passwd, _ = u.User.Password()
		db, err = sql.Open("mysql", cfg.FormatDSN())
	}
	if err != nil {
		tb.Fatal(err)
	}
	defer db.Close()
	if _, err := db.ExecContext(context.Background(), statement); err != nil {
		tb.Fatalf("%s: %v", statement, err)
	}
}

// Log is a log of a server under test that says only what went wrong inside it, with the test's own
// output: an answer says no more than that something did.
func Log(tb testing.TB) *slog.Logger {
	return slog.New(slog.NewTextHandler(output{tb}, &slog.HandlerOptions{Level: slog.LevelError}))
}

type output struct{ tb testing.TB }

func (o output) Write(b []byte) (int, error) { return o.tb.Output().Write(b) }
