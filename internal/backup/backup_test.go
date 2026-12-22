package backup

import (
	"context"
	"database/sql"
	"encoding/json"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/kanggu12/dcimsum/internal/settings"
	"github.com/kanggu12/dcimsum/internal/store"
)

// keeper is the backups of a new installation whose first user was made at installed.
func keeper(t *testing.T, installed time.Time) (*Keeper, func(key string, v any)) {
	t.Helper()
	ctx := context.Background()
	data := t.TempDir()
	st, err := store.Open(ctx, filepath.Join(data, "dcimsum.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	if err := st.Write(ctx, func(tx *sql.Tx) error {
		_, err := tx.Exec("INSERT INTO users (username, display_name, role, password_hash, created_at, updated_at) VALUES ('a', 'a', 'admin', 'x', ?, 0)", installed.UnixMilli())
		return err
	}); err != nil {
		t.Fatal(err)
	}
	sc, err := settings.NewCache(ctx, st)
	if err != nil {
		t.Fatal(err)
	}
	set := func(key string, v any) {
		t.Helper()
		b, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		text, err := settings.Check(key, b)
		if err != nil {
			t.Fatal(err)
		}
		if err := st.Write(ctx, func(tx *sql.Tx) error { return st.SetSetting(ctx, tx, key, text, "test") }); err != nil {
			t.Fatal(err)
		}
		if err := sc.Reload(ctx); err != nil {
			t.Fatal(err)
		}
	}
	return NewKeeper(st, data, "", sc, slog.New(slog.DiscardHandler), func() {}), set
}

// touch makes a file of a name in the backups folder.
func touch(t *testing.T, k *Keeper, name string) {
	t.Helper()
	if err := os.MkdirAll(k.Folder(), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(k.Folder(), name), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
}

func list(t *testing.T, k *Keeper) string {
	t.Helper()
	files, err := k.List()
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, f := range files {
		out = append(out, f.Name)
	}
	return strings.Join(out, " ")
}

// Only files named as this package names them are listed, read and deleted, whatever a request
// asks for.
func TestOnlyItsOwnFiles(t *testing.T) {
	k, _ := keeper(t, time.Now())
	if got := list(t, k); got != "" {
		t.Fatalf("a new installation has %q", got)
	}
	touch(t, k, "dcimsum-20260101-030000.db")
	touch(t, k, "dcimsum-20260102-030000-2.db")
	touch(t, k, "dcimsum-auto-20260103-030000.db")
	for _, other := range []string{"notes.txt", "dcimsum-old.db", "dcimsum-20260101-030000.db.part", "dcimsum-20269999-030000.db"} {
		touch(t, k, other)
	}
	if err := os.Mkdir(filepath.Join(k.Folder(), "dcimsum-20260104-030000.db"), 0o700); err != nil {
		t.Fatal(err)
	}
	want := "dcimsum-auto-20260103-030000.db dcimsum-20260102-030000-2.db dcimsum-20260101-030000.db"
	if got := list(t, k); got != want {
		t.Fatalf("listed %q, want %q", got, want)
	}
	for _, name := range []string{"notes.txt", "../dcimsum.db", "..", "", "dcimsum-20260104-030000.db", "../backups/dcimsum-20260101-030000.db", "dcimsum-20250101-030000.db"} {
		if _, _, err := k.Open(name); err != store.ErrNotFound {
			t.Errorf("opening %q: %v", name, err)
		}
		if err := k.Delete(name); err != store.ErrNotFound {
			t.Errorf("deleting %q: %v", name, err)
		}
	}
	if err := k.Delete("dcimsum-20260101-030000.db"); err != nil {
		t.Fatal(err)
	}
	if got := list(t, k); strings.Contains(got, "20260101") {
		t.Fatalf("after deleting: %q", got)
	}
}

// The daily backup is due once the time of day has passed in the installation's zone, once a day,
// also for a server that was off at the time, and not for an installation made since.
func TestDue(t *testing.T) {
	k, set := keeper(t, time.Now())
	set("install.timezone", "Asia/Seoul")
	set("backup.time", "03:00")
	at := func(s string) time.Time {
		v, err := time.Parse("2006-01-02 15:04", s)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	old := at("2026-01-01 00:00")
	auto := func(s string) []Backup { return []Backup{{At: at(s), Automatic: true}} }
	for _, tc := range []struct {
		what      string
		now       string
		installed time.Time
		files     []Backup
		want      bool
	}{
		// 03:00 in Seoul is 18:00 the day before in UTC.
		{"a minute before", "2026-03-10 17:59", old, auto("2026-03-09 18:00"), false},
		{"at the time", "2026-03-10 18:00", old, auto("2026-03-09 18:00"), true},
		{"made today", "2026-03-10 18:01", old, auto("2026-03-10 18:00"), false},
		{"off for two days", "2026-03-12 05:00", old, auto("2026-03-09 18:00"), true},
		{"one made by hand does not count", "2026-03-10 18:01", old, []Backup{{At: at("2026-03-10 18:00")}}, true},
		{"installed since", "2026-03-10 20:00", at("2026-03-10 19:00"), nil, false},
		{"nobody set it up yet", "2026-03-10 20:00", time.Time{}, nil, false},
		{"set up while the clock was ahead", "2026-03-10 20:00", at("2031-01-01 00:00"), nil, true},
		{"one from a clock that was ahead", "2026-03-10 18:01", old, auto("2031-01-01 00:00"), true},
	} {
		if got := k.due(at(tc.now), tc.installed, tc.files); got != tc.want {
			t.Errorf("%s: %v", tc.what, got)
		}
	}
	// A day that has 23 hours: the next one is at 03:00 by the clock on the wall.
	set("install.timezone", "Europe/Berlin")
	if next := k.slot(at("2026-03-28 12:00")).next; !next.Equal(at("2026-03-29 01:00")) {
		t.Errorf("after the clocks go forward: %v", next.UTC())
	}
}

// The daily backup is a whole database, made once, and the oldest automatic ones go when there are
// more than set; what was made by hand stays.
func TestDaily(t *testing.T) {
	ctx := context.Background()
	now := time.Now()
	k, set := keeper(t, now.Add(-72*time.Hour))
	set("backup.time", now.UTC().Add(-time.Minute).Format("15:04"))
	set("backup.keep", 2)
	touch(t, k, "dcimsum-20200101-030000.db")
	touch(t, k, "dcimsum-auto-20200101-030000.db")
	touch(t, k, "dcimsum-auto-20200102-030000.db")
	half := "dcimsum-auto-20200103-030000.db.part"
	touch(t, k, half)
	if err := os.Chtimes(filepath.Join(k.Folder(), half), now.Add(-48*time.Hour), now.Add(-48*time.Hour)); err != nil {
		t.Fatal(err)
	}

	set("backup.enabled", false)
	if err := k.Tick(ctx, now); err != nil || strings.Count(list(t, k), "auto") != 2 {
		t.Fatalf("switched off: %v, %s", err, list(t, k))
	}
	if next, _, _ := k.Status(); !next.IsZero() {
		t.Errorf("switched off, the next is %v", next)
	}
	set("backup.enabled", true)
	// The second look is a minute later, as the server's is.
	for i := range 2 {
		if err := k.Tick(ctx, now.Add(time.Duration(i)*time.Minute)); err != nil {
			t.Fatal(err)
		}
	}
	files, err := k.List()
	if err != nil || len(files) != 3 || !files[0].Automatic || files[1].Name != "dcimsum-auto-20200102-030000.db" || files[2].Name != "dcimsum-20200101-030000.db" {
		t.Fatalf("after the daily one: %s, %v", list(t, k), err)
	}
	if _, err := os.Stat(filepath.Join(k.Folder(), half)); err == nil {
		t.Error("a half backup of two days ago is still there")
	}
	st, err := store.OpenAsIs(ctx, filepath.Join(k.Folder(), files[0].Name))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if err := st.Whole(ctx); err != nil {
		t.Fatal(err)
	}
}

// A daily backup that cannot be made says why, is not tried again every minute, and the word goes
// once one is made.
func TestDailyFails(t *testing.T) {
	ctx := context.Background()
	now := time.Now()
	k, set := keeper(t, now.Add(-72*time.Hour))
	set("backup.time", now.UTC().Add(-time.Minute).Format("15:04"))
	// A file where the folder should be.
	if err := os.WriteFile(k.Folder(), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := k.Tick(ctx, now); err == nil {
		t.Fatal("made a backup in a folder that cannot be")
	}
	if _, failed, at := k.Status(); failed == "" || !at.Equal(now) {
		t.Fatalf("status: %q %v", failed, at)
	}
	if err := os.Remove(k.Folder()); err != nil {
		t.Fatal(err)
	}
	if err := k.Tick(ctx, now.Add(time.Minute)); err != nil || list(t, k) != "" {
		t.Fatalf("a minute later: %v, %q", err, list(t, k))
	}
	if err := k.Tick(ctx, now.Add(retryAfter)); err != nil || !strings.Contains(list(t, k), "auto") {
		t.Fatalf("an hour later: %v, %q", err, list(t, k))
	}
	if _, failed, _ := k.Status(); failed != "" {
		t.Errorf("still says %q", failed)
	}
}

// A backup cut off before its end never has a backup's name.
func TestHalfABackup(t *testing.T) {
	k, _ := keeper(t, time.Now())
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := k.Make(ctx, Kind{}); err == nil {
		t.Fatal("a canceled backup was made")
	}
	err := filepath.WalkDir(k.Folder(), func(path string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			t.Errorf("left %s", path)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
}
