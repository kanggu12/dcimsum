package importer

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/kanggu12/dcimsum/internal/store"
	"github.com/kanggu12/dcimsum/internal/store/storetest"
)

func openStore(t *testing.T) *store.Store {
	t.Helper()
	s, err := store.Open(context.Background(), storetest.Where(t, filepath.Join(t.TempDir(), "dcimsum.db")))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

// env is an import's surroundings with a seal that can be read back and an audit log that counts.
func env(s *store.Store, audits *int) Env {
	return Env{
		Store: s,
		CheckSecret: func(kind, secret, passphrase string) error {
			if kind == "ssh_key" && !strings.HasPrefix(secret, "-----BEGIN") {
				return errors.New("not a private key")
			}
			return nil
		},
		Seal: func(id int64, secret, passphrase string) ([]byte, error) { return []byte("sealed:" + secret), nil },
		Audit: func(tx *sql.Tx, entity, action string, id int64, summary string, before, after any) error {
			*audits++
			return nil
		},
	}
}

// errRollback makes a write give back everything it did.
var errRollback = errors.New("roll back")

// run imports d into s the way the API does: one write, rolled back on any problem or a dry run.
func run(t *testing.T, s *store.Store, d *Document, opts Options) *Result {
	t.Helper()
	var audits int
	var res *Result
	err := s.Write(context.Background(), func(tx *sql.Tx) error {
		var err error
		if res, err = Apply(context.Background(), env(s, &audits), tx, d, opts); err != nil {
			return err
		}
		if !res.Applied {
			return errRollback
		}
		return nil
	})
	if err != nil && !errors.Is(err, errRollback) {
		t.Fatal(err)
	}
	return res
}

func export(t *testing.T, s *store.Store) *Document {
	t.Helper()
	d, err := Export(context.Background(), s, s.Read(), time.Unix(0, 0), ExportOptions{Pictures: true})
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func asJSON(t *testing.T, v any) string {
	t.Helper()
	b, err := json.MarshalIndent(v, "", " ")
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func ptr[T any](v T) *T { return &v }

// sample is a small installation with one of everything, written as a person would write the file.
func sample() *Document {
	return &Document{
		Format: Format, Version: Version,
		Sites:       []Site{{Name: "North"}, {Name: "South", Description: "second building"}},
		Rooms:       []Room{{Site: "North", Name: "Hall A", WidthMM: 12000, DepthMM: 9000}, {Site: "South", Name: "Hall A", WidthMM: 6000, DepthMM: 6000, TileMM: 500}},
		RoomObjects: []RoomObject{{Site: "North", Room: "Hall A", Kind: "cooling", Label: "CRAH 1", XMM: 0, YMM: 0, WMM: 1200, DMM: 900}},
		Roles:       []Role{{Name: "Compute", Color: "#336699"}},
		Racks: []Rack{
			{Site: "North", Room: "Hall A", Name: "A01", XMM: ptr(int64(1200)), YMM: ptr(int64(1800)), MaxWeightKG: ptr(1200.5)},
			{Site: "South", Room: "Hall A", Name: "A01", XMM: ptr(int64(600)), YMM: ptr(int64(600)), HeightU: 48, Tags: []string{"lab"}},
		},
		Credentials: []Credential{
			{Name: "ops", Kind: "ssh_password", Username: "ops", Secret: "a password", Sudo: "nopasswd"},
			{Name: "bmc", Kind: "bmc", Username: "admin"},
			{Name: "reader", Kind: "snmp_v3", Username: "reader", AuthProtocol: "sha256", PrivProtocol: "aes", Secret: "signs with", Passphrase: "encrypts with"},
		},
		Gateways: []Gateway{{Name: "Busan", Description: "by the sea", KeepReading: true}},
		AccessPaths: []AccessPath{{Name: "via bastion", Hops: []Hop{{Host: "192.0.2.1", Credential: "ops"}}}, {Name: "to Busan", Gateway: ptr("Busan")},
			{Name: "within Busan", Gateway: ptr("Busan"), Hops: []Hop{{Host: "10.1.0.1", Credential: "ops"}}}},
		CredentialRules: []CredentialRule{{Credential: "ops", Purpose: "ssh", Match: "role", Value: "Compute", Priority: 5}, {Credential: "bmc", Purpose: "bmc", Match: "room", Value: "North/Hall A"}},
		Devices: []Device{
			{Name: "cn01", Role: "Compute", Site: "North", Room: "Hall A", Rack: "A01", PositionU: ptr(int64(1)), HeightU: ptr(int64(2)), WeightKG: ptr(32.45),
				HostIP: "198.51.100.1", BMCAddress: "192.0.2.101", AccessPath: "via bastion", Serial: "S1", Tags: []string{"gpu"},
				Credentials: map[string]string{"bmc": "bmc"}},
			{Name: "cn02", Site: "North", Room: "Hall A", Rack: "A01", PositionU: ptr(int64(3)), HeightU: ptr(int64(2)), HostIP: "198.51.100.2"},
			{Name: "sw01", Kind: "switch", Site: "South", Room: "Hall A", Rack: "A01", PositionU: ptr(int64(48)), FullDepth: ptr(false),
				HostIP: "198.51.100.3", SNMPEnabled: ptr(true), SNMPAddress: "192.0.2.103:1161", Credentials: map[string]string{"snmp": "reader"}},
			{Name: "spare", Status: "planned", CollectEnabled: ptr(false)},
		},
		Cables: []Cable{{Kind: "fiber", LengthM: ptr(3.0), A: End{"cn01", "eth0"}, B: &End{"sw01", "Ethernet1"}},
			// One whose other end nobody has followed yet.
			{Kind: "copper", Label: "found", A: End{"sw01", "Ethernet2"}}},
		Prefixes:     []Prefix{{CIDR: "198.51.100.0/24", Name: "hosts", VLAN: ptr(int64(100)), Site: "North"}},
		Reservations: []Reservation{{Address: "198.51.100.254", Name: "gateway"}, {Address: "198.51.100.1", Device: "cn01"}},
	}
}

// An export read back into an empty installation and exported again is the same file: nothing
// is lost or changed on the way, which is what moving an installation needs.
func TestRoundTrip(t *testing.T) {
	a := openStore(t)
	res := run(t, a, sample(), Options{})
	if !res.Applied || len(res.Problems) != 0 {
		t.Fatalf("%s", asJSON(t, res))
	}
	if res.Counts["device"].Created != 4 || res.Counts["cable"].Created != 2 || res.Counts["credential_rule"].Created != 2 {
		t.Fatalf("%s", asJSON(t, res.Counts))
	}
	first := export(t, a)
	// The secret went in, sealed, and does not come out.
	if text := asJSON(t, first); strings.Contains(text, "a password") || strings.Contains(text, "signs with") || strings.Contains(text, "encrypts with") {
		t.Fatal("an export has a secret in it")
	}
	if first.Rooms[0].TileMM != 600 || first.Devices[0].Name != "cn01" || first.Devices[0].Credentials["bmc"] != "bmc" {
		t.Fatalf("%s", asJSON(t, first))
	}

	// How a switch is read over SNMP goes with it, and a server says nothing of it.
	if sw := first.Devices[slices.IndexFunc(first.Devices, func(d Device) bool { return d.Name == "sw01" })]; sw.SNMPEnabled == nil || !*sw.SNMPEnabled || sw.SNMPAddress != "192.0.2.103:1161" || first.Devices[0].SNMPEnabled != nil {
		t.Fatalf("%s", asJSON(t, first.Devices))
	}

	// Through JSON, as a file goes.
	var again Document
	if err := json.Unmarshal([]byte(asJSON(t, first)), &again); err != nil {
		t.Fatal(err)
	}
	b := openStore(t)
	if res := run(t, b, &again, Options{}); !res.Applied {
		t.Fatalf("%s", asJSON(t, res))
	}
	if got, want := asJSON(t, export(t, b)), asJSON(t, first); got != want {
		t.Fatalf("the second export differs:\n%s\nfirst:\n%s", got, want)
	}

	// A file from before there were gateways leaves a path where it begins, and one that names none there takes it away.
	for _, p := range first.AccessPaths {
		if gate := *p.Gateway; (gate == "Busan") != strings.Contains(p.Name, "Busan") {
			t.Errorf("%s begins at %q", p.Name, gate)
		}
	}
	old := &Document{Format: Format, Version: Version, AccessPaths: []AccessPath{{Name: "within Busan", Description: "said later", Hops: []Hop{{Host: "10.1.0.1", Credential: "ops"}}}}}
	if res := run(t, b, old, Options{Mode: "update"}); !res.Applied || res.Counts["access_path"].Updated != 1 {
		t.Fatalf("%s", asJSON(t, res))
	}
	if p := export(t, b).AccessPaths; !slices.ContainsFunc(p, func(p AccessPath) bool { return p.Description == "said later" && *p.Gateway == "Busan" }) {
		t.Errorf("%s", asJSON(t, p))
	}
	if res := run(t, b, &again, Options{Mode: "update"}); !res.Applied {
		t.Fatalf("%s", asJSON(t, res))
	}

	// Imported again over itself, everything is skipped (create) or unchanged (update).
	res = run(t, b, &again, Options{Mode: "update"})
	for entity, c := range res.Counts {
		if c.Created+c.Updated != 0 {
			t.Fatalf("%s changed on a second import: %+v", entity, c)
		}
	}
}

// One problem anywhere stores nothing, and every problem is listed, not only the first.
func TestProblemsStoreNothing(t *testing.T) {
	s := openStore(t)
	d := sample()
	d.Devices = append(d.Devices,
		Device{Name: "clash", Site: "North", Room: "Hall A", Rack: "A01", PositionU: ptr(int64(2)), HeightU: ptr(int64(1))},
		Device{Name: "lost", Rack: "Z99"},
		Device{Name: "odd", Status: "sleeping"},
		Device{Name: "nameless", Role: "Storage"},
	)
	d.Cables = append(d.Cables, Cable{A: End{"cn01", "eth0"}, B: &End{"ghost", "p1"}})
	res := run(t, s, d, Options{})
	if res.Applied {
		t.Fatal("applied with problems")
	}
	codes := map[string]string{}
	values := map[string]string{}
	for _, p := range res.Problems {
		codes[p.Key] = p.Code
		values[p.Key] = p.Value
	}
	// A value the schema refuses comes back as it was, beside the schema's words.
	if values["odd"] != "sleeping" {
		t.Fatalf("the refused status came back as %q: %s", values["odd"], asJSON(t, res.Problems))
	}
	if codes["clash"] != "overlap" || codes["lost"] != "not_found" || codes["odd"] != "invalid" || codes["nameless"] != "not_found" ||
		codes["cn01 eth0 - ghost p1"] != "not_found" {
		t.Fatalf("%s", asJSON(t, res.Problems))
	}
	if n := len(export(t, s).Devices); n != 0 {
		t.Fatalf("%d devices stored after a failed import", n)
	}
}

// A dry run says what would happen and stores nothing.
func TestDryRun(t *testing.T) {
	s := openStore(t)
	res := run(t, s, sample(), Options{DryRun: true})
	if res.Applied || len(res.Problems) != 0 || res.Counts["device"].Created != 4 {
		t.Fatalf("%s", asJSON(t, res))
	}
	if n := len(export(t, s).Sites); n != 0 {
		t.Fatalf("%d sites stored by a dry run", n)
	}
}

// An update changes only the fields the file has: a sheet of serial numbers leaves the
// addresses alone.
func TestUpdateOnlyWhatTheFileHas(t *testing.T) {
	s := openStore(t)
	run(t, s, sample(), Options{})
	var d Document
	if err := json.Unmarshal([]byte(`{"format":"dcimsum","version":1,"devices":[{"name":"cn01","serial":"S1-NEW"},{"name":"cn02","rack":""}]}`), &d); err != nil {
		t.Fatal(err)
	}
	res := run(t, s, &d, Options{Mode: "update"})
	if !res.Applied || res.Counts["device"].Updated != 2 {
		t.Fatalf("%s", asJSON(t, res))
	}
	out := export(t, s)
	byName := map[string]Device{}
	for _, v := range out.Devices {
		byName[v.Name] = v
	}
	if c := byName["cn01"]; c.Serial != "S1-NEW" || c.HostIP != "198.51.100.1" || c.Rack != "A01" || c.AccessPath != "via bastion" {
		t.Fatalf("cn01: %+v", c)
	}
	// An empty rack takes the device out of its rack, and its unit with it.
	if c := byName["cn02"]; c.Rack != "" || c.PositionU != nil || c.HostIP != "198.51.100.2" {
		t.Fatalf("cn02: %+v", c)
	}
	// In create mode the same file changes nothing.
	res = run(t, s, &d, Options{})
	if res.Counts["device"].Skipped != 2 {
		t.Fatalf("%s", asJSON(t, res))
	}
}

// With CreateMissing a device list that names racks nobody drew makes them, in rows behind the
// racks already there, and the room it makes grows to hold them.
func TestCreateMissing(t *testing.T) {
	s := openStore(t)
	run(t, s, &Document{Format: Format, Version: Version, Sites: []Site{{Name: "North"}}}, Options{})
	var devices []Device
	for i := range 12 {
		devices = append(devices, Device{Name: "n" + string(rune('a'+i)), Room: "Hall C", Rack: "R" + string(rune('a'+i)), PositionU: ptr(int64(1)), Role: "Web"})
	}
	res := run(t, s, &Document{Format: Format, Version: Version, Devices: devices}, Options{})
	if res.Applied {
		t.Fatal("made missing racks without being asked")
	}
	res = run(t, s, &Document{Format: Format, Version: Version, Devices: devices}, Options{CreateMissing: true})
	if !res.Applied || res.Counts["rack"].Created != 12 || res.Counts["room"].Created != 1 || res.Counts["role"].Created != 1 {
		t.Fatalf("%s", asJSON(t, res))
	}
	out := export(t, s)
	room := out.Rooms[0]
	for _, k := range out.Racks {
		if *k.XMM+k.WidthMM > room.WidthMM || *k.YMM+k.DepthMM > room.DepthMM {
			t.Fatalf("rack %s at %d,%d is outside the room %dx%d", k.Name, *k.XMM, *k.YMM, room.WidthMM, room.DepthMM)
		}
	}
	// Ten to a row: the eleventh starts the next row.
	if *out.Racks[10].YMM == *out.Racks[0].YMM {
		t.Fatalf("%s", asJSON(t, out.Racks))
	}
}

// With several sites a sheet that names rooms and no site says where those to make go: once for all of them, and a row that
// names a site keeps it.
func TestSiteOfNewRooms(t *testing.T) {
	s := openStore(t)
	run(t, s, &Document{Format: Format, Version: Version, Sites: []Site{{Name: "North"}, {Name: "South"}}, Rooms: []Room{{Site: "South", Name: "Hall A"}}}, Options{})
	devices := []Device{{Name: "a1", Room: "Hall A", Rack: "R1"}, {Name: "b1", Room: "Hall B", Rack: "R1"}, {Name: "b2", Room: "Hall B", Rack: "R1"}, {Name: "c1", Site: "South", Room: "Hall C", Rack: "R1"}}
	d := &Document{Format: Format, Version: Version, Devices: devices}
	if res := run(t, s, d, Options{CreateMissing: true}); res.Applied {
		t.Fatal("made a room in a site that nobody named")
	}
	if res := run(t, s, d, Options{CreateMissing: true, NewRoomSite: "Nroth"}); res.Applied || !strings.Contains(asJSON(t, res), `"Nroth"`) {
		t.Fatalf("a slip in the name of the site made one: %s", asJSON(t, res))
	}
	if res := run(t, s, d, Options{CreateMissing: true, NewRoomSite: "North"}); !res.Applied || res.Counts["room"].Created != 2 {
		t.Fatalf("%s", asJSON(t, res))
	}
	at := map[string]string{}
	for _, r := range export(t, s).Rooms {
		at[r.Name] += r.Site
	}
	if at["Hall A"] != "South" || at["Hall B"] != "North" || at["Hall C"] != "South" {
		t.Fatalf("%v", at)
	}
}

// "Mounted on" is the face where a row says one, and somebody's own column where it holds days or places.
func TestGuessByWhatIsInAColumn(t *testing.T) {
	for in, want := range map[string]bool{"Rear": true, "앞면": true, "": true, "2024-03-01": false, "Rail kit B": false} {
		table := &Table{Columns: []string{"Name", "Mounted on"}, Rows: [][]string{{"a"}, {"b", in}}}
		if got := table.Guess().Has("face"); got != want {
			t.Errorf("%q: taken for the face: %v, want %v", in, got, want)
		}
	}
	// The day of one column does not hide the face in another.
	if got := (&Table{Columns: []string{"Name", "Mounted on", "Face"}, Rows: [][]string{{"a", "2024-01-01", "rear"}}}).Guess(); got["face"] != 2 || !got.Has("name") {
		t.Errorf("Face after Mounted on: %v", got)
	}
	// A name that means nothing else is taken as it is, and what is wrong in it is said.
	if table := (&Table{Columns: []string{"Name", "Face"}, Rows: [][]string{{"a", "north"}}}); !table.Guess().Has("face") {
		t.Error("a column named Face is not the face")
	}
}

// A file written by hand may leave out where racks stand and how big rooms are: new racks are
// placed in rows and new rooms grow to hold them; a rack or room there already keeps its own.
// With more than one room, a rack that names none is a problem that says so.
func TestHandWrittenFile(t *testing.T) {
	s := openStore(t)
	d := &Document{Format: Format, Version: Version, Sites: []Site{{Name: "North"}}, Rooms: []Room{{Name: "Hall A"}}}
	for i := range 14 {
		d.Racks = append(d.Racks, Rack{Name: fmt.Sprintf("R%02d", i+1)})
	}
	if res := run(t, s, d, Options{}); !res.Applied {
		t.Fatalf("%s", asJSON(t, res))
	}
	out := export(t, s)
	room := out.Rooms[0]
	if room.WidthMM < 12000 || room.DepthMM < 9000 {
		t.Fatalf("%+v", room)
	}
	seen := map[[2]int64]bool{}
	for _, k := range out.Racks {
		if *k.XMM+k.WidthMM > room.WidthMM || *k.YMM+k.DepthMM > room.DepthMM || seen[[2]int64{*k.XMM, *k.YMM}] {
			t.Fatalf("rack %s at %d,%d in a room %dx%d", k.Name, *k.XMM, *k.YMM, room.WidthMM, room.DepthMM)
		}
		seen[[2]int64{*k.XMM, *k.YMM}] = true
	}
	// Again, as an update: nothing moves.
	if res := run(t, s, d, Options{Mode: "update"}); !res.Applied || res.Counts["rack"].Unchanged != 14 || res.Counts["room"].Unchanged != 1 {
		t.Fatalf("%s", asJSON(t, res))
	}
	// Someone draws R01: turned, labelled, wider and budgeted, in 500 mm tiles. The same file read
	// again as an update leaves all of it; a file that says them changes them, a budget of 0
	// saying there is none.
	label, turn, none := "A", int64(90), int64(0)
	drawn := &Document{Format: Format, Version: Version, Rooms: []Room{{Name: "Hall A", TileMM: 500}},
		Racks: []Rack{{Name: "R01", RowLabel: &label, Rotation: &turn, WidthMM: 800, PowerBudgetW: ptr(int64(5000)), MaxWeightKG: ptr(907.2)}}}
	if res := run(t, s, drawn, Options{Mode: "update"}); !res.Applied || res.Counts["rack"].Updated != 1 || res.Counts["room"].Updated != 1 {
		t.Fatalf("%s", asJSON(t, res))
	}
	if res := run(t, s, d, Options{Mode: "update"}); !res.Applied || res.Counts["rack"].Unchanged != 14 || res.Counts["room"].Unchanged != 1 {
		t.Fatalf("the file without the drawing undid it: %s", asJSON(t, res))
	}
	r01 := func() Rack {
		for _, k := range export(t, s).Racks {
			if k.Name == "R01" {
				return k
			}
		}
		t.Fatal("no R01")
		return Rack{}
	}
	if k := r01(); *k.RowLabel != "A" || *k.Rotation != 90 || k.WidthMM != 800 || k.PowerBudgetW == nil || *k.PowerBudgetW != 5000 || k.MaxWeightKG == nil || *k.MaxWeightKG != 907.2 {
		t.Fatalf("%+v", k)
	}
	if export(t, s).Rooms[0].TileMM != 500 {
		t.Fatal("the room's tiles")
	}
	empty := ""
	drawn.Racks[0].RowLabel, drawn.Racks[0].Rotation, drawn.Racks[0].PowerBudgetW, drawn.Racks[0].MaxWeightKG = &empty, &none, &none, ptr(0.0)
	if res := run(t, s, drawn, Options{Mode: "update"}); !res.Applied {
		t.Fatalf("%s", asJSON(t, res))
	}
	if k := r01(); *k.RowLabel != "" || *k.Rotation != 0 || *k.PowerBudgetW != 0 || *k.MaxWeightKG != 0 {
		t.Fatalf("said in the file: %+v", k)
	}
	// A rack added later to the room that exists goes behind the others, and the room grows.
	res := run(t, s, &Document{Format: Format, Version: Version, Racks: []Rack{{Name: "R99"}}}, Options{})
	if !res.Applied || res.Counts["rack"].Created != 1 {
		t.Fatalf("%s", asJSON(t, res))
	}
	// With a second room, a rack that names no room is a problem naming the room as the field.
	run(t, s, &Document{Format: Format, Version: Version, Rooms: []Room{{Name: "Hall B"}}}, Options{})
	res = run(t, s, &Document{Format: Format, Version: Version, Racks: []Rack{{Name: "X01"}}}, Options{})
	if res.Applied || len(res.Problems) != 1 || res.Problems[0].Code != "ambiguous" || res.Problems[0].Field != "room" {
		t.Fatalf("%s", asJSON(t, res))
	}
}

func TestFormatIsChecked(t *testing.T) {
	if err := CheckFormat(&Document{Format: "netbox", Version: 1}); !errors.Is(err, ErrUnknownFormat) {
		t.Fatal(err)
	}
	if err := CheckFormat(&Document{Format: Format, Version: 2}); !errors.Is(err, ErrUnknownFormat) {
		t.Fatal(err)
	}
}

// A removal takes out what an import created, by id, and nothing else: not something of
// someone's own, even under a name the import used. Something of theirs in the way stops all of
// it and is named.
func TestRemove(t *testing.T) {
	s := openStore(t)
	// The import, recording what it creates the way the example installation does.
	var items []Item
	var audits int
	e := env(s, &audits)
	e.Audit = func(tx *sql.Tx, entity, action string, id int64, summary string, before, after any) error {
		if action == "create" {
			items = append(items, Item{Entity: entity, ID: id})
		}
		return nil
	}
	err := s.Write(context.Background(), func(tx *sql.Tx) error {
		res, err := Apply(context.Background(), e, tx, sample(), Options{})
		if err == nil && !res.Applied {
			err = fmt.Errorf("%+v", res.Problems)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	// One of the imported devices deleted by hand, and a device of someone's own made under its
	// name afterwards: it must not be taken for the import's.
	write := func(fn func(tx *sql.Tx) error) {
		if err := s.Write(context.Background(), fn); err != nil {
			t.Fatal(err)
		}
	}
	deleteDevice := func(name string) {
		write(func(tx *sql.Tx) error {
			id, err := s.DeviceIDByName(context.Background(), tx, name)
			if err != nil {
				return err
			}
			d, err := s.GetDevice(context.Background(), tx, id)
			if err != nil {
				return err
			}
			return s.DeleteDevice(context.Background(), tx, id, d.Version, true)
		})
	}
	deleteDevice("cn01")
	// Someone's own site, their own device in one of the document's racks, cabled to one of the
	// document's devices, and their own cn01.
	mine := &Document{Format: Format, Version: Version, Sites: []Site{{Name: "Mine"}},
		Devices: []Device{{Name: "my-box", Site: "North", Room: "Hall A", Rack: "A01", PositionU: ptr(int64(20))}, {Name: "cn01"}},
		Cables:  []Cable{{A: End{"my-box", "eth0"}, B: &End{"cn02", "eth9"}}}}
	if res := run(t, s, mine, Options{}); !res.Applied {
		t.Fatalf("%s", asJSON(t, res))
	}
	remove := func() *Result {
		var audits int
		var res *Result
		err := s.Write(context.Background(), func(tx *sql.Tx) error {
			var err error
			if res, err = Remove(context.Background(), env(s, &audits), tx, items); err != nil {
				return err
			}
			if !res.Applied {
				return errRollback
			}
			return nil
		})
		if err != nil && !errors.Is(err, errRollback) {
			t.Fatal(err)
		}
		return res
	}
	res := remove()
	if res.Applied || len(res.Problems) == 0 {
		t.Fatalf("removed with someone's device in the way: %s", asJSON(t, res))
	}
	text := asJSON(t, res.Problems)
	if !strings.Contains(text, "cn02") || !strings.Contains(text, "Hall A/A01") {
		t.Fatalf("%s", text)
	}
	if n := len(export(t, s).Devices); n != 5 {
		t.Fatalf("a refused removal deleted something: %d devices left", n)
	}
	// Out of the way, it all goes, and only that: their own cn01 stays.
	deleteDevice("my-box")
	res = remove()
	if !res.Applied || res.Counts["device"].Deleted != 3 || res.Counts["site"].Deleted != 2 {
		t.Fatalf("%s", asJSON(t, res))
	}
	out := export(t, s)
	if len(out.Sites) != 1 || out.Sites[0].Name != "Mine" || len(out.Devices) != 1 || out.Devices[0].Name != "cn01" ||
		len(out.Racks)+len(out.Credentials)+len(out.Roles) != 0 {
		t.Fatalf("%s", asJSON(t, out))
	}
	// Again: nothing left to remove, and that is not a problem.
	if res := remove(); !res.Applied || len(res.Counts) != 0 {
		t.Fatalf("%s", asJSON(t, res))
	}
}
