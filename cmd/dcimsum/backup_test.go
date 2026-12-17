package main

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kanggu12/dcimsum/internal/store"
)

// Two backups in one second are two files, and neither overwrites the other.
func TestBackupTwiceInASecond(t *testing.T) {
	dir := t.TempDir()
	st, err := store.Open(context.Background(), filepath.Join(dir, "dcimsum.db"))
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

// The commands that work on the data folder leave its schema to the server: a backup copies a
// database of another schema as it is, and a command that writes refuses it.
func TestCommandsLeaveTheSchema(t *testing.T) {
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
