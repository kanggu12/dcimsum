package main

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kanggu12/dcimsum/internal/app"
	"github.com/kanggu12/dcimsum/internal/model"
	"github.com/kanggu12/dcimsum/internal/store"
	"github.com/kanggu12/dcimsum/internal/store/storetest"
	"github.com/kanggu12/dcimsum/internal/vault"
)

// Two backups in one second are two files, and neither overwrites the other.
func TestBackupTwiceInASecond(t *testing.T) {
	dir := t.TempDir()
	st, err := store.Open(context.Background(), databaseOf(t, dir))
	if err != nil {
		t.Fatal(err)
	}
	st.Close()
	seen := map[string]bool{}
	for range 3 {
		out, errOut, code := cli(t, "", "backup", "--data", dir)
		if code != 0 {
			t.Fatalf("backup: %d %q", code, errOut)
		}
		seen[strings.TrimSpace(out)] = true
	}
	files, _ := filepath.Glob(filepath.Join(dir, "backups", "dcimsum-*.db"))
	if len(seen) != 3 || len(files) != 3 {
		t.Fatalf("names %v, files %v", seen, files)
	}
}

// A backup is put back over a database that went on since: the devices are those of the backup, the
// later database is kept beside it, the sessions are gone, and the command says when the secret key
// is another one.
func TestRestore(t *testing.T) {
	storetest.OnlySQLite(t)
	ctx := context.Background()
	dir := t.TempDir()
	path := filepath.Join(dir, "dcimsum.db")
	device := func(name string) {
		t.Helper()
		st, err := store.Open(ctx, path)
		if err != nil {
			t.Fatal(err)
		}
		defer st.Close()
		if err := st.Write(ctx, func(tx *sql.Tx) error {
			_, err := st.CreateDevice(ctx, tx, &model.DeviceInput{Name: name, Kind: "server", Status: "active", HeightU: 1, Face: "front", FullDepth: true, Bays: 1, Bay: 1, PDUPhases: 1,
				SSHPort: 22, BMCProtocol: "auto", BMCTLS: "pin", Tags: model.Tags{}}, false)
			return err
		}); err != nil {
			t.Fatal(err)
		}
	}
	names := func(path string) string {
		t.Helper()
		st, err := store.OpenAsIs(ctx, path)
		if err != nil {
			t.Fatal(err)
		}
		defer st.Close()
		list, _, err := st.ListDevices(ctx, st.Read(), store.DeviceFilter{})
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, d := range list {
			out = append(out, d.Name)
		}
		return strings.Join(out, " ")
	}
	device("first")
	// A key of its own for the database: the folder has none, as a new server would.
	st, err := store.Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	v, err := vault.Load(filepath.Join(t.TempDir(), "secret.key"), "")
	if err == nil {
		err = app.SaveKeyCheck(ctx, st, v, nil)
	}
	st.Close()
	if err != nil {
		t.Fatal(err)
	}
	out, errOut, code := cli(t, "", "backup", "--data", dir)
	if code != 0 {
		t.Fatalf("backup: %d %q", code, errOut)
	}
	copied := filepath.Base(strings.TrimSpace(out))
	device("second")

	// Without a file, the command lists what there is.
	if _, errOut, code := cli(t, "", "restore", "--data", dir); code != 1 || !strings.Contains(errOut, copied) {
		t.Fatalf("restore without a file: %d %q", code, errOut)
	}
	// Beside a running server it does nothing.
	release, err := app.LockDataFolder(dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, errOut, code := cli(t, "", "restore", copied, "--data", dir); code != 1 || !strings.Contains(errOut, "stop it first") {
		t.Fatalf("beside a server: %d %q", code, errOut)
	}
	release()
	if got := names(path); got != "first second" {
		t.Fatalf("before the restore: %q", got)
	}

	out, errOut, code = cli(t, "", "restore", copied, "--data", dir)
	if code != 0 || !strings.Contains(out, "with 1 device.") || !strings.Contains(errOut, "another secret key") {
		t.Fatalf("restore: %d %q %q", code, out, errOut)
	}
	if got := names(path); got != "first" {
		t.Fatalf("after the restore: %q", got)
	}
	kept, _ := filepath.Glob(path + ".before-*")
	if len(kept) != 1 || names(kept[0]) != "first second" {
		t.Fatalf("kept %v", kept)
	}
	// On a new server, the folder is made.
	fresh := filepath.Join(t.TempDir(), "data")
	if out, errOut, code := cli(t, "", "restore", filepath.Join(dir, "backups", copied), "--data", fresh); code != 0 || strings.Contains(out, "kept") {
		t.Fatalf("restore on a new server: %d %q %q", code, out, errOut)
	}
	if got := names(filepath.Join(fresh, "dcimsum.db")); got != "first" {
		t.Fatalf("the new server has %q", got)
	}
}

// What is not a whole dcimsum backup is refused, and the database stays as it was.
func TestRestoreRefuses(t *testing.T) {
	storetest.OnlySQLite(t)
	ctx := context.Background()
	dir := t.TempDir()
	path := filepath.Join(dir, "dcimsum.db")
	st, err := store.Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	st.Close()
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	other := t.TempDir()
	file := func(name string, b []byte) string {
		p := filepath.Join(other, name)
		if err := os.WriteFile(p, b, 0o600); err != nil {
			t.Fatal(err)
		}
		return p
	}
	// Another program's database, and one of a dcimsum that is newer.
	sqlite := func(name, query string) string {
		p := filepath.Join(other, name)
		db, err := sql.Open("sqlite", p)
		if err != nil {
			t.Fatal(err)
		}
		defer db.Close()
		if _, err := db.Exec(query); err != nil {
			t.Fatal(err)
		}
		return p
	}
	newer := file("newer.db", before)
	sqlite("newer.db", "PRAGMA user_version = 999")
	// One someone added a trigger to: it would make every new user an admin from then on.
	planted := file("planted.db", before)
	sqlite("planted.db", "CREATE TRIGGER extra AFTER INSERT ON users BEGIN UPDATE users SET role = 'admin'; END")
	// Pages of nothing in the middle: the file opens, and is not whole.
	torn := append([]byte{}, before...)
	for i := len(torn) / 4; i < len(torn)*3/4; i++ {
		torn[i] = 0
	}
	for _, tc := range []struct{ src, says string }{
		{filepath.Join(other, "none.db"), "there is no file"},
		{file("words.db", []byte("not a database at all")), "not a dcimsum backup"},
		{file("empty.db", nil), "not a dcimsum backup"},
		{sqlite("other.db", "CREATE TABLE things (id INTEGER); PRAGMA user_version = 1"), "not a dcimsum backup"},
		{newer, "newer dcimsum"},
		{planted, "a trigger or a view"},
		{file("torn.db", torn), "damaged"},
		{path, "the database in use"},
		{other, "not a file"},
	} {
		_, errOut, code := cli(t, "", "restore", tc.src, "--data", dir)
		if code != 1 || !strings.Contains(errOut, tc.says) {
			t.Errorf("%s: %d %q, want %q", filepath.Base(tc.src), code, errOut, tc.says)
		}
		if after, err := os.ReadFile(path); err != nil || string(after) != string(before) {
			t.Fatalf("%s: the database changed (%v)", tc.src, err)
		}
	}
	if left, _ := filepath.Glob(path + ".*"); len(left) != 0 {
		t.Errorf("left behind: %v", left)
	}
}

// The commands that work on the data folder leave its schema to the server: a backup copies a
// database of another schema as it is, and a command that writes refuses it.
func TestCommandsLeaveTheSchema(t *testing.T) {
	storetest.OnlySQLite(t)
	ctx := context.Background()
	for _, tc := range []struct {
		version int
		says    string
	}{{0, "brings it up to date"}, {999, "newer dcimsum"}} {
		dir := t.TempDir()
		path := filepath.Join(dir, "dcimsum.db")
		st, err := store.Open(ctx, path)
		if err != nil {
			t.Fatal(err)
		}
		// Another version's schema, by its number.
		err = st.Write(ctx, func(tx *sql.Tx) error {
			_, err := tx.ExecContext(ctx, fmt.Sprintf("PRAGMA user_version = %d", tc.version))
			return err
		})
		st.Close()
		if err != nil {
			t.Fatal(err)
		}
		before, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		out, errOut, code := cli(t, "", "backup", "--data", dir)
		if code != 0 {
			t.Fatalf("schema %d, backup: %d %q", tc.version, code, errOut)
		}
		copied, err := store.OpenAsIs(ctx, strings.TrimSpace(out))
		if err != nil {
			t.Fatal(err)
		}
		v, err := copied.SchemaVersion(ctx)
		copied.Close()
		if err != nil || v != tc.version {
			t.Fatalf("the copy is at schema %d, %v", v, err)
		}
		_, errOut, code = cli(t, "", "admin", "forget-secrets", "--data", dir)
		if code == 0 || !strings.Contains(errOut, tc.says) {
			t.Fatalf("schema %d, forget-secrets: %d %q", tc.version, code, errOut)
		}
		if after, err := os.ReadFile(path); err != nil || string(after) != string(before) {
			t.Fatalf("schema %d: the database changed (%v)", tc.version, err)
		}
	}
}

// With the data on a server, a backup is a file as ever and goes back into that database. A file that
// lies in the data folder from before is not taken for the one in use.
func TestRestoreIntoAServer(t *testing.T) {
	if !storetest.Server() {
		t.Skip("takes a database server")
	}
	ctx := context.Background()
	dir := t.TempDir()
	where := databaseOf(t, dir)
	st, err := store.Open(ctx, where)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	addSite := func(name string) {
		t.Helper()
		if err := st.Write(ctx, func(tx *sql.Tx) error {
			_, err := st.CreateSite(ctx, tx, &model.SiteInput{Name: name})
			return err
		}); err != nil {
			t.Fatal(err)
		}
	}
	addSite("first")
	out, errOut, code := cli(t, "", "backup", "--data", dir)
	if code != 0 {
		t.Fatalf("backup: %d %q", code, errOut)
	}
	copied := filepath.Base(strings.TrimSpace(out))
	addSite("second")

	// Not beside a server on that database, wherever it runs.
	member, err := st.Join(ctx, model.Server{Name: "one at work"})
	if err != nil {
		t.Fatal(err)
	}
	if _, errOut, code := cli(t, "", "restore", copied, "--data", dir); code != 1 || !strings.Contains(errOut, "stop it first") {
		t.Fatalf("beside a server: %d %q", code, errOut)
	}
	member.Leave()
	if out, errOut, code = cli(t, "", "restore", copied, "--data", dir); code != 0 {
		t.Fatalf("restore: %d %q %q", code, out, errOut)
	}
	if sites, err := st.ListSites(ctx, st.Read()); err != nil || len(sites) != 1 || sites[0].Name != "first" {
		t.Fatalf("%v, %v", sites, err)
	}

	// The same backup as a file in the folder, for who goes back to that.
	t.Setenv("DCIMSUM_DATABASE_URL", "")
	if out, errOut, code = cli(t, "", "restore", copied, "--data", dir, "--to-file"); code != 0 {
		t.Fatalf("restore to a file: %d %q %q", code, out, errOut)
	}
	if err := os.WriteFile(filepath.Join(dir, "dcimsum.lock"), []byte("postgres://db.example.com/dcim\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"backup"}, {"restore", copied}, {"admin", "forget-secrets"}} {
		if _, errOut, code := cli(t, "", append(args, "--data", dir)...); code != 1 || !strings.Contains(errOut, "keeps its data in postgres://db.example.com/dcim") {
			t.Errorf("%v on the file of before: %d %q", args, code, errOut)
		}
	}
}
