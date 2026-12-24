package store

import (
	"context"
	"database/sql"
	"errors"
	"net"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"golang.org/x/sys/unix"

	"github.com/kanggu12/dcimsum/internal/health"
	"github.com/kanggu12/dcimsum/internal/model"
	"github.com/kanggu12/dcimsum/internal/store/dialect"
	"github.com/kanggu12/dcimsum/internal/store/storetest"
)

// What one of the databases takes another way than the others, and what is to come out the same.

// newBox is a device with nothing but a name and what change sets.
func newBox(t *testing.T, s *Store, name string, change func(*model.DeviceInput)) (id int64) {
	t.Helper()
	in := &model.DeviceInput{Name: name, Kind: "server", Status: "active", HeightU: 1, Face: "front", Bays: 1, Bay: 1, SSHPort: 22, BMCProtocol: "auto", BMCTLS: "pin", PDUPhases: 1, Tags: model.Tags{}}
	if change != nil {
		change(in)
	}
	if err := s.Write(context.Background(), func(tx *sql.Tx) (err error) {
		id, err = s.CreateDevice(context.Background(), tx, in, false)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	return id
}

// read stores what a full read over SSH found.
func read(t *testing.T, s *Store, device int64, source string, facts map[string]any) {
	t.Helper()
	ctx := context.Background()
	if err := s.Write(ctx, func(tx *sql.Tx) error {
		run, err := s.StartRun(ctx, tx, device, source, "full", nil)
		if err != nil {
			return err
		}
		return s.FinishRun(ctx, tx, run, device, source, &Observation{Facts: facts, Owned: func(string) bool { return true }}, "ok", "", "", 1)
	}); err != nil {
		t.Fatal(err)
	}
}

// An account has one way to be written, but for capitals: the limit on wrong passwords would count
// each of the others for itself.
func TestUserByItsNameAlone(t *testing.T) {
	s := open(t)
	ctx := context.Background()
	if err := s.Write(ctx, func(tx *sql.Tx) error {
		_, err := s.CreateUser(ctx, tx, &NewUser{Username: "kim", Role: "admin", PasswordHash: "x", Locale: "en"})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"kim", "KIM"} {
		if u, err := s.UserByName(ctx, s.Read(), name); err != nil || u.Username != "kim" {
			t.Errorf("%q: %v, %v", name, u, err)
		}
	}
	for _, name := range []string{"kim\x00", "kim\x01", "\u200bkim", "kim ", "ｋｉｍ", "kím", "kIm\u00ad"} {
		if u, err := s.UserByName(ctx, s.Read(), name); !errors.Is(err, ErrNotFound) {
			t.Errorf("%q: %v, %v", name, u, err)
		}
	}
}

// Racks that are numbered and swap their numbers in one save.
func TestFreeRackNames(t *testing.T) {
	s := open(t)
	ctx := context.Background()
	if err := s.Write(ctx, func(tx *sql.Tx) error {
		site, err := s.CreateSite(ctx, tx, &model.SiteInput{Name: "Main"})
		if err != nil {
			return err
		}
		room, err := s.CreateRoom(ctx, tx, &model.RoomInput{SiteID: site, Name: "Hall", WidthMM: 10000, DepthMM: 10000, TileMM: 600})
		if err != nil {
			return err
		}
		var ids []int64
		// The rack with the id 1 is called 2, and the other way round.
		for _, name := range []string{"2", "1"} {
			id, err := s.CreateRack(ctx, tx, &model.RackInput{RoomID: room, Name: name, WidthMM: 600, DepthMM: 1200, HeightU: 42, Status: "active", Tags: model.Tags{}})
			if err != nil {
				return err
			}
			ids = append(ids, id)
		}
		return s.FreeRackNames(ctx, tx, ids)
	}); err != nil {
		t.Fatal(err)
	}
}

// A device that answers with a zero byte, and a tag with one, stop no page: PostgreSQL reads no JSON
// that has one.
func TestZeroBytes(t *testing.T) {
	s := open(t)
	ctx := context.Background()
	box := newBox(t, s, "box", func(d *model.DeviceInput) { d.Tags = model.Tags{"a\x00b", `c\u0000`} })
	read(t, s, box, "redfish", map[string]any{"bmc.nics": []any{map[string]any{"name": "NIC\x00x", "mac": "02:00:00:00:00:01"}}})
	owners, err := macOwners(ctx, s.Read(), []string{"02:00:00:00:00:01"})
	if err != nil || len(owners) != 1 {
		t.Errorf("whose address it is: %v, %v", owners, err)
	}
	for tag, want := range map[string]int64{"ab": 1, `c\u0000`: 1, "b": 0} {
		if _, n, err := s.ListDevices(ctx, s.Read(), DeviceFilter{Tag: tag}); err != nil || n != want {
			t.Errorf("devices with the tag %q: %d, %v", tag, n, err)
		}
	}
}

// A tag in capitals is another one than in small letters.
func TestTagsAreExact(t *testing.T) {
	s := open(t)
	newBox(t, s, "small", func(d *model.DeviceInput) { d.Tags = model.Tags{"gpu"} })
	newBox(t, s, "large", func(d *model.DeviceInput) { d.Tags = model.Tags{"GPU"} })
	got, _, err := s.ListDevices(context.Background(), s.Read(), DeviceFilter{Tag: "GPU"})
	if err != nil || len(got) != 1 || got[0].Name != "large" {
		t.Errorf("%d devices, %v", len(got), err)
	}
}

// A file system with a path longer than an index takes.
func TestLongSubject(t *testing.T) {
	s := open(t)
	ctx := context.Background()
	box := newBox(t, s, "box", nil)
	long := strings.Repeat("/a-long-folder-name", 200)
	full := func(mount string) any {
		return map[string]any{"mount": mount, "fstype": "xfs", "used_bytes": 99.0, "available_bytes": 1.0}
	}
	for range 2 {
		// The second time the faults are there already, and are the same ones.
		read(t, s, box, "ssh", map[string]any{"os.hostname": "box", "storage.filesystems": []any{full(long + "/a"), full(long + "/b"), full("/data")}})
	}
	var all, open int
	if err := s.Read().QueryRowContext(ctx, "SELECT count(*), count(DISTINCT subject) FROM issues WHERE code = ? AND closed_at IS NULL", health.Filesystem).Scan(&all, &open); err != nil || all != 3 || open != 3 {
		t.Errorf("%d faults of %d file systems, %v", all, open, err)
	}
	if got := health.Short("/data"); got != "/data" {
		t.Errorf("a short one became %q", got)
	}
}

// A device without what the list is sorted by comes last either way, whatever the database does with
// nothing.
func TestSortWithNothing(t *testing.T) {
	s := open(t)
	one, two := "10.0.0.1", "10.0.0.2"
	newBox(t, s, "none", nil)
	newBox(t, s, "two", func(d *model.DeviceInput) { d.HostIP = &two })
	newBox(t, s, "one", func(d *model.DeviceInput) { d.HostIP = &one })
	for sort, want := range map[string][]string{"host_ip": {"one", "two", "none"}, "-host_ip": {"two", "one", "none"}} {
		list, _, err := s.ListDevices(context.Background(), s.Read(), DeviceFilter{Sort: sort, Limit: 10})
		var got []string
		for _, d := range list {
			got = append(got, d.Name)
		}
		if err != nil || !slices.Equal(got, want) {
			t.Errorf("%s: %v, want %v, %v", sort, got, want, err)
		}
	}
}

// MySQL keeps a table that a first start made before it was cut off, and the next start goes on.
func TestStartAfterACut(t *testing.T) {
	ctx := context.Background()
	if !storetest.Server() {
		t.Skip("a file is made in one transaction")
	}
	s, err := OpenAsIs(ctx, storetest.Where(t, filepath.Join(t.TempDir(), "dcimsum.db")))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if s.kind == Postgres {
		t.Skip("PostgreSQL makes the tables in one transaction")
	}
	ms, err := loadMigrations(s.folder())
	if err != nil {
		t.Fatal(err)
	}
	for _, st := range s.statements(ms[0]) {
		if made(st) == "meta" {
			if _, err := s.w.ExecContext(ctx, dialect.Own+st); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := s.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
}

// A connection to a server that is gone without a word is given up after as long as a statement may
// wait, also with a write under way.
func TestDialGivesUp(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	c, err := dial(context.Background(), "tcp", ln.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	raw, err := c.(*net.TCPConn).SyscallConn()
	if err != nil {
		t.Fatal(err)
	}
	var wait int
	var asked error
	if err := raw.Control(func(fd uintptr) {
		wait, asked = unix.GetsockoptInt(int(fd), unix.IPPROTO_TCP, unix.TCP_USER_TIMEOUT)
	}); err != nil || asked != nil {
		t.Fatal(err, asked)
	}
	if int64(wait) != lockWait.Milliseconds() {
		t.Errorf("it is given up after %d ms, want %v", wait, lockWait)
	}
}

// MariaDB answers without a filter of row ids: with it, the audit log of the NetBoxes that ran,
// read newest first, was empty on 13.1.2 while two were there (TestFollowNetBox in internal/api).
func TestMariaDBWithoutRowidFilter(t *testing.T) {
	s := open(t)
	if s.kind != MariaDB {
		t.Skip("MariaDB only")
	}
	var v string
	if err := s.Read().QueryRow("SELECT @@optimizer_switch").Scan(&v); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(v, "rowid_filter=off") {
		t.Errorf("%s", v)
	}
}

// A MySQL and a MariaDB give up on a question that nobody waits for any more, and a copy of everything takes its time.
func TestReadsComeToAnEnd(t *testing.T) {
	s := open(t)
	ask := map[Kind]string{MySQL: "SELECT @@session.max_execution_time / 1000", MariaDB: "SELECT @@session.max_statement_time"}[s.Kind()]
	if ask == "" {
		t.Skip("whoever goes away ends the question there")
	}
	limit := func(db *sql.DB) (n float64) {
		t.Helper()
		if err := db.QueryRow(ask).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	if n := limit(s.r); n != longestRead.Seconds() {
		t.Errorf("a question is given %v s", n)
	}
	if n := limit(s.w); n != 0 {
		t.Errorf("a write is given %v s", n)
	}
	s.r.SetMaxOpenConns(1)
	if err := s.Backup(context.Background(), filepath.Join(t.TempDir(), "copy.db")); err != nil {
		t.Fatal(err)
	}
	if n := limit(s.r); n != longestRead.Seconds() {
		t.Errorf("after a copy a question is given %v s", n)
	}
}
